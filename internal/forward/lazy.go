package forward

import (
	"context"
	"errors"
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
	// note says why the fallback serves, and is its reason while it is up.
	note string
	// noFallback is true once the fallback was asked for and there is none: a refusal then stands.
	noFallback bool
	// changed is closed and replaced at every report, so any number of connections can wait for one.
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

// publishLocked wakes the waiting connections at every report, and delivers a state that changed.
func (l *lazy) publishLocked(s Status) {
	close(l.changed)
	l.changed = make(chan struct{})
	if s != l.status {
		l.status = s
		deliver(l.updates, s)
	}
}

func (l *lazy) accept(ln net.Listener) {
	defer l.wg.Done()
	acceptEach(l.ctx, ln, l.c.retryDelay(), func(conn net.Conn) {
		l.wg.Add(1)
		safego.Go(func() {
			defer l.wg.Done()
			l.serve(conn)
		})
	})
}

// acceptEach hands every connection to handle until the listener is closed. Any other error is taken to be passing
// (too many open files, say), and accepting goes on after a pause.
func acceptEach(ctx context.Context, ln net.Listener, pause time.Duration, handle func(net.Conn)) {
	for {
		conn, err := ln.Accept()
		switch {
		case err == nil:
			handle(conn)
		case errors.Is(err, net.ErrClosed):
			return
		default:
			select {
			case <-ctx.Done():
				return
			case <-time.After(pause):
			}
		}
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

// knocker is a forward that can be asked to look at the cluster again; the channel closes when that look is done.
type knocker interface{ knock() <-chan struct{} }

// awaitForward waits for the forward behind the listener, starting it for the first connection: up gives its port, lost
// or refused gives nothing. A connection that finds it lost makes it look at the cluster once more first.
func (l *lazy) awaitForward() (int, bool) {
	l.retryRefused()
	inner := l.startInner()
	if inner == nil {
		return 0, false
	}
	limit := time.NewTimer(l.c.firstUseTimeout())
	defer limit.Stop()
	if k, ok := inner.(knocker); ok && inner.Status().State == Lost && !l.wait(k.knock(), limit.C) {
		return 0, false
	}
	for {
		port, done, changed := l.look()
		if done {
			return port, port != 0
		}
		if !l.wait(changed, limit.C) {
			return 0, false
		}
	}
}

// wait is true when the channel closed, and false when the forward was stopped or the safety net ran out.
func (l *lazy) wait(done <-chan struct{}, limit <-chan time.Time) bool {
	select {
	case <-done:
		return true
	case <-l.ctx.Done():
	case <-limit:
	}
	return false
}

// retryRefused drops a forward whose refusal stood because there was nothing to fall back to, so that the next one
// starts over and asks again: the question may have failed in passing.
func (l *lazy) retryRefused() {
	l.mu.Lock()
	old := l.inner
	drop := l.noFallback && old != nil && old.Status().State != Up
	if drop {
		l.inner, l.noFallback = nil, false
	}
	l.mu.Unlock()
	if drop {
		old.Stop()
	}
}

// look reads the forward behind the listener: done with its port when it is up, done with 0 when it will not come up,
// and otherwise the channel that closes at its next report.
func (l *lazy) look() (port int, done bool, changed <-chan struct{}) {
	l.mu.Lock()
	inner, changed, standing := l.inner, l.changed, l.spec.Fallback == nil || l.noFallback
	l.mu.Unlock()
	if inner == nil {
		return 0, true, changed
	}
	st := inner.Status()
	switch {
	case st.State == Up:
		return st.LocalPort, true, changed
	case st.State == Lost || st.Denied && standing:
		return 0, true, changed
	}
	return 0, false, changed
}

// innerSpec is the spec of the forward behind the listener: on a port of its own, started now.
func (l *lazy) innerSpec() Spec {
	spec := l.spec
	spec.LocalPort, spec.OnFirstUse, spec.Fallback, spec.FrontPort = 0, false, nil, l.port
	return spec
}

// startInner is the forward behind the listener, started by the first caller.
func (l *lazy) startInner() Handle {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.inner != nil || l.ctx.Err() != nil {
		return l.inner
	}
	inner, err := l.c.Start(l.ctx, l.innerSpec())
	if err != nil {
		l.publishLocked(Status{State: Lost, Reason: describe(err), LocalPort: l.port})
		return nil
	}
	l.inner, l.note, l.noFallback = inner, "", false
	l.publishLocked(Status{State: Starting, Reason: reasonFirstConnection, LocalPort: l.port})
	l.wg.Add(1)
	safego.Go(func() { l.follow(inner) })
	return inner
}

// follow shows the state of the forward behind the listener as this one's own, on this one's port. A refusal by the
// cluster turns to the fallback, once.
func (l *lazy) follow(inner Handle) {
	defer l.wg.Done()
	for inner != nil {
		select {
		case sent := <-inner.Updates():
			st := settled(inner, sent)
			switch {
			case !l.follows(inner):
				return // another took its place
			case st.Denied && l.mayFallBack():
				inner = l.fallBack(inner, st)
			case st.State != Stopped:
				l.show(st)
			}
		case <-inner.Done():
			return
		case <-l.ctx.Done():
			return
		}
	}
}

// settled is the state to act on for a state the forward sent: the forward's own when a later attempt has succeeded
// since, because a refusal that was overtaken is no longer true.
func settled(inner Handle, sent Status) Status {
	if now := inner.Status(); now.State == Up {
		return now
	}
	return sent
}

// follows says whether the forward is still the one behind the listener.
func (l *lazy) follows(inner Handle) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.inner == inner
}

func (l *lazy) show(st Status) {
	l.mu.Lock()
	defer l.mu.Unlock()
	// A cluster that stopped answering is news when it answers again: the question of a fallback is open again.
	l.noFallback = l.noFallback && !st.Unreachable
	st.LocalPort = l.port
	if st.State == Up && l.note != "" {
		st.Reason = l.note
	}
	l.publishLocked(st)
}

func (l *lazy) mayFallBack() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.spec.Fallback != nil && !l.noFallback
}

// fallBack puts the fallback's forward in the place of the refused one and returns the one to follow from here; nil when
// the fallback failed too, so the next connection starts over, or when the refused one was replaced meanwhile.
func (l *lazy) fallBack(refused Handle, st Status) Handle {
	// A connection may have dropped the refused forward since its follower last looked. While it is still the one behind
	// the listener, only this follower can make it droppable, so it stays until this turn is over.
	if !l.follows(refused) {
		return nil
	}
	fw, note, ok := l.spec.Fallback(l.ctx)
	if !ok {
		l.mu.Lock()
		l.noFallback = true
		l.mu.Unlock()
		l.show(settled(refused, st))
		return refused
	}
	refused.Stop()
	next, err := fw.Start(l.ctx, l.innerSpec())
	l.mu.Lock()
	l.inner, l.note = next, note
	if err != nil {
		l.inner = nil
		l.publishLocked(Status{State: Lost, Denied: true, LocalPort: l.port,
			Reason: st.Reason + "; the service proxy was tried and failed: " + describe(err)})
	}
	l.mu.Unlock()
	if err != nil {
		return nil
	}
	// A forward that is up from its start reports nothing until it changes.
	l.show(next.Status())
	return next
}
