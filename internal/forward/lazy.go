package forward

import (
	"context"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/loopback"
	"github.com/kubemoot/kubectl-deck/internal/safego"
)

// firstUseTimeout is the safety net on a connection that waits for the forward its own arrival started; the normal path
// ends when the forward reports up or lost.
const firstUseTimeout = 2 * time.Minute

const reasonFirstConnection = "starting on the first connection"

// lazy is a forward that starts on its first connection. It listens on the local port at once, on the loopback addresses
// only, and passes each connection to an ordinary forward on a port of its own, which it starts for the first one.
type lazy struct {
	c         *Client
	spec      Spec
	ctx       context.Context
	cancel    context.CancelFunc
	listeners []net.Listener
	port      int
	updates   chan Status
	done      chan struct{}
	wg        sync.WaitGroup

	mu     sync.Mutex
	status Status
	// inner is the forward behind the listener, nil until the first connection.
	inner Handle
	// changed is closed and replaced at every new status, so any number of connections can wait for one.
	changed chan struct{}
}

func (c *Client) startLazy(ctx context.Context, spec Spec) (Handle, error) {
	listeners, err := loopback.ListenBoth(spec.LocalPort)
	if err != nil {
		return nil, fmt.Errorf("%w (%s): %w", ErrPortInUse, loopback.Display(spec.LocalPort), err)
	}
	addr, ok := listeners[0].Addr().(*net.TCPAddr)
	if !ok {
		closeAll(listeners)
		return nil, fmt.Errorf("the listener has no port: %s", listeners[0].Addr())
	}
	ctx, cancel := context.WithCancel(ctx)
	l := &lazy{
		c: c, spec: spec, ctx: ctx, cancel: cancel, listeners: listeners, port: addr.Port,
		updates: make(chan Status, updateBuffer), done: make(chan struct{}), changed: make(chan struct{}),
		status: Status{State: Waiting, LocalPort: addr.Port},
	}
	for _, ln := range listeners {
		l.wg.Add(1)
		safego.Go(func() { l.accept(ln) })
	}
	safego.Go(l.end)
	return l, nil
}

func closeAll(listeners []net.Listener) {
	for _, ln := range listeners {
		_ = ln.Close()
	}
}

// end waits for the forward to be stopped, then takes everything down.
func (l *lazy) end() {
	<-l.ctx.Done()
	closeAll(l.listeners)
	l.wg.Wait()
	l.mu.Lock()
	inner := l.inner
	l.mu.Unlock()
	if inner != nil {
		inner.Stop()
	}
	l.publish(Status{State: Stopped, LocalPort: l.port})
	close(l.done)
}

func (l *lazy) Status() Status {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.status
}

func (l *lazy) Updates() <-chan Status { return l.updates }

func (l *lazy) Done() <-chan struct{} { return l.done }

func (l *lazy) Stop() {
	l.cancel()
	<-l.done
}

func (l *lazy) publish(s Status) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.publishLocked(s)
}

func (l *lazy) publishLocked(s Status) {
	if s == l.status {
		return
	}
	l.status = s
	close(l.changed)
	l.changed = make(chan struct{})
	deliver(l.updates, s)
}

func (l *lazy) accept(ln net.Listener) {
	defer l.wg.Done()
	for {
		conn, err := ln.Accept()
		if err != nil {
			return // the listener was closed
		}
		l.wg.Add(1)
		safego.Go(func() {
			defer l.wg.Done()
			l.serve(conn)
		})
	}
}

// serve starts the forward if this is the first connection, and carries the connection once it is up; a forward that
// cannot come up closes it.
func (l *lazy) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	port, ok := l.awaitForward()
	if !ok {
		return
	}
	var d net.Dialer
	up, err := d.DialContext(l.ctx, "tcp", loopback.Addr(port))
	if err != nil {
		return
	}
	defer func() { _ = up.Close() }()
	stop := context.AfterFunc(l.ctx, func() {
		_ = conn.Close()
		_ = up.Close()
	})
	defer stop()
	pipe(conn, up)
}

// pipe copies both ways until both directions have ended.
func pipe(a, b net.Conn) {
	done := make(chan struct{})
	safego.Go(func() {
		defer close(done)
		copyHalf(a, b)
	})
	copyHalf(b, a)
	<-done
}

// copyHalf copies one direction and tells the reader of the other end that no more is coming. A copy that fails closes
// both ends, so the other direction ends too.
func copyHalf(dst, src net.Conn) {
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		_ = src.Close()
		return
	}
	if c, ok := dst.(interface{ CloseWrite() error }); ok {
		_ = c.CloseWrite()
	}
}

// awaitForward starts the forward behind the listener once, and waits for its state: up gives its port, lost or refused
// gives nothing.
func (l *lazy) awaitForward() (int, bool) {
	inner := l.startInner()
	if inner == nil {
		return 0, false
	}
	limit := time.NewTimer(firstUseTimeout)
	defer limit.Stop()
	for {
		l.mu.Lock()
		st, changed := l.status, l.changed
		l.mu.Unlock()
		switch {
		case st.State == Up:
			return inner.Status().LocalPort, true
		case st.State == Lost || st.Denied:
			return 0, false
		}
		select {
		case <-changed:
		case <-l.ctx.Done():
			return 0, false
		case <-limit.C:
			return 0, false
		}
	}
}

// startInner is the forward behind the listener, started by the first caller.
func (l *lazy) startInner() Handle {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.inner != nil || l.ctx.Err() != nil {
		return l.inner
	}
	spec := l.spec
	spec.LocalPort, spec.OnFirstUse = 0, false
	inner, err := l.c.Start(l.ctx, spec)
	if err != nil {
		l.publishLocked(Status{State: Lost, Reason: describe(err), LocalPort: l.port})
		return nil
	}
	l.inner = inner
	l.publishLocked(Status{State: Starting, Reason: reasonFirstConnection, LocalPort: l.port})
	l.wg.Add(1)
	safego.Go(func() { l.follow(inner) })
	return inner
}

// follow shows the state of the forward behind the listener as this one's own, on this one's port.
func (l *lazy) follow(inner Handle) {
	defer l.wg.Done()
	for {
		select {
		case <-inner.Updates():
		case <-l.ctx.Done():
			return
		}
		st := inner.Status()
		if st.State == Stopped {
			continue
		}
		st.LocalPort = l.port
		l.publish(st)
	}
}
