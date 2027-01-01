package forward

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/watch"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/kube"
	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
	"github.com/kubemoot/kubectl-deck/internal/loopback"
	"github.com/kubemoot/kubectl-deck/internal/safego"
)

// ReasonNoReadyPod is the reason of a forward that waits because its target has no Ready pod yet.
const ReasonNoReadyPod = "waiting for a Ready pod"

// DefaultRetryDelay paces a retry after a failure: a forward that ended with an error, or a watch
// that could not open. It is a pause between attempts after something failed, never the way deck
// waits for a normal change; those arrive as watch events.
const DefaultRetryDelay = 2 * time.Second

const updateBuffer = 8

// Backend carries bytes from a local port to one pod. It returns when the forward ends: nil after
// ctx is cancelled, an error when the connection or the listener failed. ready is called once with
// the local port the forward listens on.
type Backend interface {
	Forward(ctx context.Context, namespace, pod string, localPort, remotePort int, ready func(localPort int)) error
}

// Client is the Forwarder that follows its target through the Kubernetes API.
type Client struct {
	Kubernetes kube.Client
	Backend    Backend
	RetryDelay time.Duration
	// Events says the machine woke or its network changed; nil hears nothing of it.
	Events Signals
	// FirstUseTimeout is the safety net of a connection waiting for a forward's first use; zero is the default.
	FirstUseTimeout time.Duration
}

var _ Forwarder = (*Client)(nil)

// Start begins a forward. It fails at once when the local port is taken by another program;
// anything that can change later (no Ready pod, no such Service) becomes a status.
func (c *Client) Start(ctx context.Context, spec Spec) (Handle, error) {
	if spec.LocalPort != 0 && !loopback.Available(spec.LocalPort) {
		return nil, fmt.Errorf("%w (%s)", ErrPortInUse, loopback.Display(spec.LocalPort))
	}
	if spec.OnFirstUse {
		return c.startLazy(ctx, spec)
	}
	ctx, cancel := context.WithCancel(ctx)
	r := &run{
		c: c, spec: spec, ctx: ctx, cancel: cancel,
		res:      resolver{client: c.Kubernetes},
		wake:     make(chan struct{}, 1),
		updates:  make(chan Status, updateBuffer),
		rechecks: make(chan struct{}, 1),
		done:     make(chan struct{}),
		local:    spec.LocalPort,
		status:   Status{State: Starting, LocalPort: spec.LocalPort},
	}
	safego.Go(r.loop)
	return r, nil
}

func (c *Client) retryDelay() time.Duration {
	if c.RetryDelay > 0 {
		return c.RetryDelay
	}
	return DefaultRetryDelay
}

func (c *Client) firstUseTimeout() time.Duration {
	if c.FirstUseTimeout > 0 {
		return c.FirstUseTimeout
	}
	return firstUseTimeout
}

// run is one forward.
type run struct {
	c      *Client
	spec   Spec
	res    resolver
	ctx    context.Context
	cancel context.CancelFunc

	wake     chan struct{}
	updates  chan Status
	rechecks chan struct{}
	done     chan struct{}

	mu         sync.Mutex
	status     Status
	local      int
	current    string
	currentPrt int
	// refused is the pick whose bind the backend refused (the port is taken). Any event for the same pick, such as the
	// first watch event, leaves it alone; a different pod or port is a change and tries again.
	refused   *pick
	fwdCancel context.CancelFunc
	fwdDone   chan struct{}
	gen       int
	podWatch  context.CancelFunc
	watchWarn string
	// resolveWarn says why the target could not be read the last time, and is empty after a read that worked.
	resolveWarn string
	// notReady is true while the chosen pod is Running but not Ready: the forward is Up with that as its reason.
	notReady bool
	// denied is true while the last thing that went wrong was the cluster refusing this account (Forbidden).
	denied bool
	// dropped is true from the end of a connection that was up until the forward is up again.
	dropped bool
	// dormant is true while a dropped forward found the cluster not answering: only news (seq) makes it check again.
	dormant bool
	// seq counts the news that may mean the cluster is back; checked is its value when the last check began.
	seq, checked int
	// asked waits for the next look to be done; looking is what waits for the look under way.
	asked, looking []chan struct{}
	// door is the listener of a dormant forward, on its local port; only the loop uses it.
	door []net.Listener
}

func (r *run) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.status
}

func (r *run) Updates() <-chan Status { return r.updates }

// Rechecks delivers a signal each time the pods changed and there is still none Ready to forward to.
func (r *run) Rechecks() <-chan struct{} { return r.rechecks }

func (r *run) recheck() {
	select {
	case r.rechecks <- struct{}{}:
	default:
	}
}

func (r *run) Done() <-chan struct{} { return r.done }

func (r *run) Stop() {
	r.cancel()
	<-r.done
}

// poke asks the loop to reconcile; a wake already pending covers it.
func (r *run) poke() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *run) set(state State, reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.setLocked(state, reason)
}

// setLocked records and publishes a state; the caller holds mu. A change that depends on what the run looked like a
// moment ago makes its check and this call under one lock, so a stale report never lands after a newer one.
func (r *run) setLocked(state State, reason string) {
	if state == Up && r.resolveWarn != "" {
		reason = r.resolveWarn
	} else if state == Up && r.watchWarn != "" {
		reason = r.watchWarn
	} else if state == Up && r.notReady {
		reason = "pod " + r.current + " is not Ready; forwarding to it as chosen"
	}
	s := Status{State: state, Reason: reason, LocalPort: r.local, Pod: r.current, Denied: r.denied, Unreachable: r.dormant}
	if s != r.status {
		r.status = s
		r.publish(s)
	}
}

// publish delivers a state without blocking, so it is safe under mu.
func (r *run) publish(s Status) { deliver(r.updates, s) }

// deliver sends a state without blocking: when the reader is slow the oldest is dropped.
func deliver(updates chan Status, s Status) {
	for {
		select {
		case updates <- s:
			return
		default:
			select {
			case <-updates:
			default:
			}
		}
	}
}

// news records something that may mean the cluster is back, and asks the loop to look.
func (r *run) news() {
	r.mu.Lock()
	r.seq++
	r.mu.Unlock()
	r.poke()
}

// knock is news from a person at the port; the channel closes when the look it asks for is done.
func (r *run) knock() <-chan struct{} {
	looked := make(chan struct{})
	r.mu.Lock()
	r.asked = append(r.asked, looked)
	r.mu.Unlock()
	r.news()
	return looked
}

// looked tells those who waited for the look that it is done.
func (r *run) looked() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.looking {
		close(c)
	}
	r.looking = nil
}

// openDoor listens on the local port of a forward that has no connection and waits for news, so that a connection to
// it is news too. The connection is closed; the next one meets the forward the check brought up. A port that cannot be
// bound is left alone.
func (r *run) openDoor() {
	r.mu.Lock()
	local := r.local
	r.mu.Unlock()
	if local == 0 || r.door != nil {
		return
	}
	listeners, err := loopback.ListenBoth(local)
	if err != nil {
		return
	}
	r.door = listeners
	for _, ln := range listeners {
		safego.Go(func() {
			acceptEach(r.ctx, ln, r.c.retryDelay(), func(conn net.Conn) {
				_ = conn.Close()
				r.news()
			})
		})
	}
}

// closeDoor frees the local port.
func (r *run) closeDoor() {
	closeAll(r.door)
	r.door = nil
}

// events is the machine's news for this run, and how to stop hearing it.
func (r *run) events() (<-chan struct{}, func()) {
	if r.c.Events == nil {
		return nil, func() {
			// Nothing was subscribed to.
		}
	}
	return r.c.Events.Subscribe()
}

func (r *run) loop() {
	defer close(r.done)
	machine, unsubscribe := r.events()
	defer unsubscribe()
	r.startTargetWatch()
	for {
		r.reconcile()
		select {
		case <-r.ctx.Done():
			r.stopForward()
			r.closeDoor()
			r.mu.Lock()
			r.current = ""
			r.mu.Unlock()
			r.set(Stopped, "")
			return
		case <-r.wake:
		case <-machine:
			r.news()
		}
	}
}

// reconcile moves the forward to what the cluster says now.
func (r *run) reconcile() {
	prefer, ok := r.beginCheck()
	defer r.looked()
	if !ok {
		return
	}
	pk, notReady, err := r.resolveNow(prefer)
	var bad errUnforwardable
	switch {
	case r.ctx.Err() != nil:
		return
	case r.cannotReach(err):
		return
	case err == nil:
		r.ensureForward(pk, notReady)
	case errors.Is(err, errNoReadyPod):
		r.stopForward()
		r.set(Reconnecting, ReasonNoReadyPod)
		r.recheck()
	case errors.As(err, &bad):
		r.stopForward()
		r.deny(bad.denied)
		r.set(Lost, bad.reason)
	default:
		r.resolveFailed(err)
		time.AfterFunc(r.c.retryDelay(), r.poke)
	}
}

// beginCheck says whether to look at the cluster now, and for which pod. A dormant forward looks only when there is
// news since its last look, and shows that it is looking.
func (r *run) beginCheck() (prefer string, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.dormant && r.seq == r.checked {
		return "", false
	}
	r.checked = r.seq
	r.looking, r.asked = r.asked, nil
	if r.dormant {
		r.closeDoor()
		r.dormant = false
		r.setLocked(Reconnecting, "checking whether the cluster answers")
	}
	return r.current, true
}

// cannotReach makes a dropped forward with no connection Lost and dormant when the look got no answer from the cluster:
// it is not tried again on a timer, only when there is news.
func (r *run) cannotReach(err error) bool {
	if err == nil || kubeerr.Reachability(err) != kubeerr.NoAnswer {
		return false
	}
	r.mu.Lock()
	idle := r.dropped && r.fwdCancel == nil
	r.mu.Unlock()
	if !idle {
		return false
	}
	r.openDoor() // before the state says Lost, so the port answers whoever reads it
	r.mu.Lock()
	defer r.mu.Unlock()
	r.dormant = true
	r.setLocked(Lost, "the connection ended and the cluster did not answer ("+kubeerr.Cause(err)+
		"); deck checks again after a wake, a network change, a pod change or a new connection to the port")
	return true
}

// resolveFailed records that the target could not be read. That says nothing about a forward that is running: an Up one
// stays Up with the problem as its reason, and one still connecting reports it when it comes up. A forward that is Lost or
// refused waits for a change, and keeps its state and reason.
func (r *run) resolveFailed(err error) {
	warn := "cannot check the target: " + describe(err)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.resolveWarn = warn
	switch {
	case r.fwdCancel == nil && r.status.State != Lost && !r.status.Denied:
		r.setLocked(Reconnecting, err.Error())
	case r.status.State == Up:
		r.setLocked(Up, "")
	}
}

// resolveNow finds the pod to forward to: the one the person chose, or a Ready one of the target. notReady says the
// chosen pod is Running but not Ready.
func (r *run) resolveNow(prefer string) (pk pick, notReady bool, err error) {
	if r.spec.Pod != "" {
		return r.res.pinned(r.ctx, r.spec)
	}
	pk, err = r.res.resolve(r.ctx, r.spec, prefer)
	return pk, false, err
}

func (r *run) ensureForward(pk pick, notReady bool) {
	r.mu.Lock()
	same := r.fwdCancel != nil && r.current == pk.Pod && r.currentPrt == pk.Port
	r.notReady = notReady
	r.resolveWarn = ""
	refused := r.refused != nil && *r.refused == pk
	r.mu.Unlock()
	if refused {
		return
	}
	if same {
		r.refreshUp()
		return
	}
	r.stopForward()
	if !r.portFree() {
		return
	}
	r.startForward(pk)
}

// refreshUp refreshes the reason of an Up forward when following changes started or stopped working.
func (r *run) refreshUp() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.status.State == Up {
		r.setLocked(Up, "")
	}
}

// portFree checks the local port before a forward (re)starts. The previous forward is stopped and waited for, so a
// port that cannot be bound now is held by another program: say so and stay Lost until the next change, instead of
// retrying a bind that will keep failing.
func (r *run) portFree() bool {
	r.mu.Lock()
	local := r.local
	r.mu.Unlock()
	if local == 0 || loopback.Available(local) {
		return true
	}
	r.set(Lost, fmt.Sprintf("%s (%s)", ErrPortInUse.Error(), loopback.Display(local)))
	return false
}

func (r *run) startForward(pk pick) {
	fctx, cancel := context.WithCancel(r.ctx)
	finished := make(chan struct{})
	r.mu.Lock()
	r.gen++
	gen := r.gen
	r.current, r.currentPrt = pk.Pod, pk.Port
	r.refused = nil
	r.fwdCancel, r.fwdDone = cancel, finished
	local := r.local
	r.mu.Unlock()
	r.deny(false)
	r.set(Reconnecting, "connecting to pod "+pk.Pod)
	r.watchCurrentPod(pk.Pod)
	safego.Go(func() {
		defer close(finished)
		err := r.c.Backend.Forward(fctx, r.spec.Namespace, pk.Pod, local, pk.Port, func(lp int) { r.ready(gen, lp) })
		r.ended(fctx, gen, err)
	})
}

func (r *run) ready(gen, localPort int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if gen != r.gen {
		return
	}
	r.local = localPort
	r.denied = false
	r.dropped, r.dormant = false, false
	r.setLocked(Up, "")
}

// ended handles a forward that returned. One that this run cancelled is expected; one that ended
// by itself lost its connection, and is started again after the retry delay.
func (r *run) ended(fctx context.Context, gen int, err error) {
	// The error is read before the lock is taken: its text is the backend's code.
	end := endOf(err)
	if r.report(fctx, gen, end) && !end.portTaken {
		time.AfterFunc(r.c.retryDelay(), r.poke)
	}
}

// forwardEnd is what the error of an ended forward means, whichever way it arrived: the dial at the start, the dial of a
// reconnect or a stream that failed later.
type forwardEnd struct {
	portTaken bool
	denied    bool
	cause     string
	err       error
}

func endOf(err error) forwardEnd {
	if err == nil {
		return forwardEnd{}
	}
	return forwardEnd{
		portTaken: errors.Is(err, ErrPortInUse),
		denied:    kubeerr.IsForbidden(err),
		cause:     ": " + describe(err),
		err:       err,
	}
}

// report records the end of forward gen and says whether it was still the current one. It does all of it under one
// lock: a wake between the steps would start the next forward, and this report would then overwrite that one's state.
func (r *run) report(fctx context.Context, gen int, end forwardEnd) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if fctx.Err() != nil || gen != r.gen {
		return false
	}
	r.fwdCancel = nil
	if end.portTaken {
		r.refused = &pick{Pod: r.current, Port: r.currentPrt}
		r.setLocked(Lost, fmt.Sprintf("%s (%s)", ErrPortInUse.Error(), loopback.Display(r.local)))
		return true
	}
	r.denied = end.denied
	r.dropped = r.dropped || (r.status.State == Up && !end.denied)
	reason := "the connection to pod " + r.current + " ended" + end.cause
	asked := kubeerr.Refusal{Verb: kubeerr.VerbCreate, Resource: kubeerr.PortForwards, Namespace: r.spec.Namespace}
	if words, ok := kubeerr.Refused(end.err, asked, "forward to pod "+r.current); ok {
		reason = words
	}
	r.setLocked(Reconnecting, reason)
	return true
}

// deny records whether the last failure was the cluster refusing this account, for the next status.
func (r *run) deny(v bool) {
	r.mu.Lock()
	r.denied = v
	r.mu.Unlock()
}

// describe keeps an error to one line without the text of the wrapped transport.
func describe(err error) string {
	s := err.Error()
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

// stopForward ends the running forward, if any, and waits for it, so its port is free again.
func (r *run) stopForward() {
	r.mu.Lock()
	cancel, done := r.fwdCancel, r.fwdDone
	r.fwdCancel, r.fwdDone = nil, nil
	r.gen++
	r.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

// startTargetWatch watches what the target is made of: a Service's EndpointSlices, or the pods a
// selector or a name picks.
func (r *run) startTargetWatch() {
	opts := metav1.ListOptions{}
	var open func(context.Context) (watch.Interface, error)
	ns, k := r.spec.Namespace, r.c.Kubernetes
	podsOf := func(sel func(context.Context) (string, error)) func(context.Context) (watch.Interface, error) {
		return func(ctx context.Context) (watch.Interface, error) {
			selector, err := sel(ctx)
			if err != nil {
				return nil, err
			}
			return k.CoreV1().Pods(ns).Watch(ctx, metav1.ListOptions{LabelSelector: selector})
		}
	}
	ref, err := entry.ParseRef(r.spec.Target)
	switch {
	case err != nil:
		open = podsOf(func(context.Context) (string, error) { return r.spec.Target, nil })
	case ref.Kind == entry.ResService:
		opts.LabelSelector = serviceNameLabel + "=" + ref.Name
		open = func(ctx context.Context) (watch.Interface, error) {
			return k.DiscoveryV1().EndpointSlices(ns).Watch(ctx, opts)
		}
	case ref.Kind == entry.ResPod:
		opts.FieldSelector = "metadata.name=" + ref.Name
		open = func(ctx context.Context) (watch.Interface, error) { return k.CoreV1().Pods(ns).Watch(ctx, opts) }
	default:
		open = podsOf(func(ctx context.Context) (string, error) { return r.res.workloadSelector(ctx, ns, ref) })
	}
	safego.Go(func() { r.watchLoop(r.ctx, open, r.noteWatch) })
	if err == nil && ref.Kind == entry.ResService {
		// A Pending pod is in no slice, and a probe's result shows on the pod first. This watch only adds wakes, so it
		// says nothing when it cannot be opened (Forbidden, say): the slice watch owns the warning.
		safego.Go(func() { r.watchLoop(r.ctx, r.servicePods(ref.Name), ignoreWatchProblem) })
	}
}

// ignoreWatchProblem drops a watch error: the slice watch reports its own, and the pod watch only adds wakes.
func ignoreWatchProblem(error) {
	// Nothing to report: see the slice watch.
}

// errNothingToWatch ends a watch loop that has nothing to watch: it is not a failure to retry, and not news.
var errNothingToWatch = errors.New("nothing to watch")

// servicePods watches the pods a Service selects; a Service with no selector has none to watch.
func (r *run) servicePods(name string) func(context.Context) (watch.Interface, error) {
	return func(ctx context.Context) (watch.Interface, error) {
		svc, err := r.c.Kubernetes.CoreV1().Services(r.spec.Namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return nil, err
		}
		if len(svc.Spec.Selector) == 0 {
			return nil, errNothingToWatch
		}
		return r.c.Kubernetes.CoreV1().Pods(r.spec.Namespace).Watch(ctx, metav1.ListOptions{LabelSelector: selectorOf(svc)})
	}
}

// watchCurrentPod watches the pod being forwarded to, so its deletion or a change of readiness is
// seen at once; it replaces the watch of the pod before it.
func (r *run) watchCurrentPod(pod string) {
	r.mu.Lock()
	if r.podWatch != nil {
		r.podWatch()
	}
	ctx, cancel := context.WithCancel(r.ctx)
	r.podWatch = cancel
	r.mu.Unlock()
	opts := metav1.ListOptions{FieldSelector: "metadata.name=" + pod}
	open := func(ctx context.Context) (watch.Interface, error) {
		return r.c.Kubernetes.CoreV1().Pods(r.spec.Namespace).Watch(ctx, opts)
	}
	safego.Go(func() { r.watchLoop(ctx, open, r.noteWatch) })
}

// watchLoop turns every event of a watch into a wake. A watch that closes or cannot open is opened
// again after the retry delay.
func (r *run) watchLoop(ctx context.Context, open func(context.Context) (watch.Interface, error), note func(error)) {
	for ctx.Err() == nil {
		w, err := open(ctx)
		if errors.Is(err, errNothingToWatch) {
			return
		}
		if err != nil {
			note(err)
		} else {
			note(nil)
			// A change between the last resolve and the watch opening is not in the stream:
			// resolve once more now that nothing can be missed.
			r.news()
			r.drain(ctx, w)
			w.Stop()
			r.poke()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(r.c.retryDelay()):
		}
	}
}

func (r *run) drain(ctx context.Context, w watch.Interface) {
	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-w.ResultChan():
			if !ok {
				return
			}
			r.news()
		}
	}
}

// noteWatch records that following changes does not work, so an Up forward says so.
func (r *run) noteWatch(err error) {
	r.mu.Lock()
	warn := ""
	if err != nil {
		warn = "not following pod changes: " + describe(err)
	}
	changed := warn != r.watchWarn
	r.watchWarn = warn
	r.mu.Unlock()
	if changed {
		r.poke()
	}
}
