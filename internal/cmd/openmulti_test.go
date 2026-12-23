package cmd

import (
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spf13/cobra"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/portcheck"
	"github.com/kubemoot/kubectl-deck/internal/resource"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

const (
	passPort   = "pass --port with one of these ports"
	pageLine   = "HTTP 200 text/html in 7 ms"
	chosenWord = "the only port that serves a web page"
)

// stopCounter is a forward that counts how often it is stopped.
type stopCounter struct {
	*fakeHandle
	stops *atomic.Int32
}

func (s stopCounter) Stop() { s.stops.Add(1) }

// manyForwarder starts one forward per port, each with a port of its own, and counts starts and stops.
type manyForwarder struct {
	mu     sync.Mutex
	next   int
	starts int
	stops  atomic.Int32
}

func (f *manyForwarder) Start(context.Context, forward.Spec) (forward.Handle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	f.starts++
	h := &fakeHandle{updates: make(chan forward.Status, 4), done: make(chan struct{}), status: forward.Status{State: forward.Up, LocalPort: 3000 + f.next}}
	return stopCounter{fakeHandle: h, stops: &f.stops}, nil
}

func multiService(names ...string) *corev1.Service {
	svc := webService(nsApps)
	svc.Spec.Ports = nil
	for i, n := range names {
		svc.Spec.Ports = append(svc.Spec.Ports, corev1.ServicePort{Name: n, Port: int32(1000 + i)})
	}
	return svc
}

// multiHarness is the resource harness whose forwards are counted and whose look at a port answers by the port's declared
// name: the names in pages serve a web page, every other name answers something else.
func multiHarness(t *testing.T, objects []runtime.Object, pages ...string) (*harness, *manyForwarder, *atomic.Int32) {
	t.Helper()
	h, _ := resourceHarness(t, nsApps, objects)
	fwd := &manyForwarder{}
	inner := h.app.newSession
	h.app.newSession = func(ctx context.Context, errOut io.Writer) (*session.Session, error) {
		s, err := inner(ctx, errOut)
		if err == nil {
			s.Forwarder = fwd
		}
		return s, err
	}
	var looks atomic.Int32
	h.app.inspect = func(_ context.Context, address, declared string) portcheck.Report {
		looks.Add(1)
		declared = strings.TrimPrefix(declared, "named:") // the ports here are named, not protocols
		for _, p := range pages {
			if p == declared {
				return portcheck.Report{Open: true, Page: true, Address: address, Line: pageLine}
			}
		}
		return portcheck.Report{Address: "localhost:1", Line: declared + " answered something else"}
	}
	return h, fwd, &looks
}

// raiseTo lifts the counter to n when it is lower.
func raiseTo(c *atomic.Int32, n int32) {
	for m := c.Load(); n > m; m = c.Load() {
		if c.CompareAndSwap(m, n) {
			return
		}
	}
}

func TestSeveralPortsOpenTheOnlyOneThatServesAWebPage(t *testing.T) {
	h, fwd, _ := multiHarness(t, []runtime.Object{multiService("alpha", "beta", "gamma")}, "beta")
	if err := openUntilBrowser(t, h, svcWeb); err != nil {
		t.Fatal(err)
	}
	out := h.errOut.String()
	if !strings.Contains(out, "chose port 1001 (beta): "+chosenWord) || len(h.br.opened) != 1 || !strings.HasPrefix(h.br.opened[0], "http://svc-web.localhost:") {
		t.Fatalf("%q %v", out, h.br.opened)
	}
	if fwd.starts != 3 {
		t.Fatalf("every port is forwarded to and looked at: %d starts", fwd.starts)
	}
	if got := fwd.stops.Load(); got != 3 {
		t.Fatalf("the two forwards not chosen stop at once, the chosen one when the command ends: %d stops", got)
	}
}

func TestSeveralPortsThatServePagesOpenNothingAndListEachPort(t *testing.T) {
	h, fwd, _ := multiHarness(t, []runtime.Object{multiService("alpha", "beta", "gamma")}, "alpha", "gamma")
	err := h.run(t, openVerb, svcWeb)
	if err == nil || !strings.Contains(err.Error(), passPort) || len(h.br.opened) != 0 {
		t.Fatalf("%v %v", err, h.br.opened)
	}
	out := h.errOut.String()
	for _, want := range []string{"port 1000 (alpha): " + pageLine, "port 1001 (beta): beta answered something else", "port 1002 (gamma): " + pageLine} {
		if !strings.Contains(out, want) {
			t.Errorf("%q lacks %q", out, want)
		}
	}
	if fwd.stops.Load() != 3 {
		t.Fatalf("every forward stops: %d", fwd.stops.Load())
	}
}

func TestSeveralPortsThatServeNoPageOpenNothing(t *testing.T) {
	h, fwd, _ := multiHarness(t, []runtime.Object{multiService("alpha", "beta")})
	if err := h.run(t, openVerb, svcWeb); err == nil || !strings.Contains(err.Error(), passPort) || len(h.br.opened) != 0 {
		t.Fatalf("%v %v", err, h.br.opened)
	}
	if strings.Count(h.errOut.String(), "answered something else") != 2 || fwd.stops.Load() != 2 {
		t.Fatalf("%q %d", h.errOut.String(), fwd.stops.Load())
	}
}

func TestMoreThanTheCapOfPortsAreCountedAndOnlyTheCapIsLookedAt(t *testing.T) {
	var names []string
	for i := 0; i < resource.MaxProbePorts+8; i++ {
		names = append(names, "p"+strconv.Itoa(i))
	}
	h, fwd, looks := multiHarness(t, []runtime.Object{multiService(names...)})
	err := h.run(t, openVerb, svcWeb)
	if err == nil || !strings.Contains(err.Error(), passPort) {
		t.Fatal(err)
	}
	if looks.Load() != resource.MaxProbePorts || fwd.starts != resource.MaxProbePorts {
		t.Fatalf("%d looks, %d forwards", looks.Load(), fwd.starts)
	}
	if !strings.Contains(h.errOut.String(), "8 more ports were not looked at: deck looks at 32 at most") {
		t.Fatalf("%q", h.errOut.String())
	}
}

func TestPortsAreLookedAtAFewAtATime(t *testing.T) {
	var names []string
	for i := 0; i < 3*maxConcurrentProbes; i++ {
		names = append(names, "p"+strconv.Itoa(i))
	}
	h, _, _ := multiHarness(t, []runtime.Object{multiService(names...)})
	var inside, started atomic.Int32
	var maxInside atomic.Int32
	reached := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	h.app.inspect = func(_ context.Context, address, _ string) portcheck.Report {
		started.Add(1)
		n := inside.Add(1)
		raiseTo(&maxInside, n)
		if n == maxConcurrentProbes {
			once.Do(func() { close(reached) })
		}
		<-release
		inside.Add(-1)
		return portcheck.Report{Address: address, Line: "x"}
	}
	done := make(chan error, 1)
	go func() { done <- h.run(t, openVerb, svcWeb) }()
	<-reached
	if got := started.Load(); got != maxConcurrentProbes {
		t.Fatalf("%d looks have started while %d are allowed at once", got, maxConcurrentProbes)
	}
	close(release)
	if err := <-done; err == nil {
		t.Fatal("no port serves a page")
	}
	if got := maxInside.Load(); got != maxConcurrentProbes {
		t.Fatalf("at most %d at once, saw %d", maxConcurrentProbes, got)
	}
}

func TestAPlainNameServiceWithSeveralPortsLooksAtThemToo(t *testing.T) {
	h, _, _ := multiHarness(t, []runtime.Object{multiService("alpha", "beta")}, "alpha")
	if err := openUntilBrowser(t, h, "web"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.errOut.String(), "chose port 1000 (alpha)") {
		t.Fatalf("%q", h.errOut.String())
	}
}

func TestAWorkloadWithSeveralDeclaredPortsLooksAtThemAndAPodWithNoneNeedsAPort(t *testing.T) {
	pod := appPod(true)
	pod.Spec.Containers[0].Ports = []corev1.ContainerPort{{Name: "alpha", ContainerPort: 1}, {Name: "beta", ContainerPort: 2}}
	h, _, _ := multiHarness(t, []runtime.Object{pod}, "beta")
	if err := openUntilBrowser(t, h, "pod/api-1"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.errOut.String(), "chose port 2 (beta)") {
		t.Fatalf("%q", h.errOut.String())
	}
	bare := appPod(true)
	bare.Spec.Containers[0].Ports = nil
	bare.ObjectMeta = metav1.ObjectMeta{Name: "api-1", Namespace: nsApps}
	h, _, _ = multiHarness(t, []runtime.Object{bare})
	err := h.run(t, openVerb, "po/api-1")
	if err == nil || !strings.Contains(err.Error(), "pass --port with the port number") {
		t.Fatal(err)
	}
}

// choicesPlan opens a session of the harness and builds the plan to look at the ports of the Service web, as open does.
func choicesPlan(t *testing.T, h *harness) (*session.Session, openPlan, *cobra.Command) {
	t.Helper()
	s, err := h.app.newSession(context.Background(), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	built, err := resource.Build(context.Background(), s.Current().Client, resource.Request{Ref: resource.Ref{Kind: resource.Service, Name: "web"}, Namespace: nsApps})
	if err != nil || len(built.Choices) == 0 {
		t.Fatalf("%+v %v", built, err)
	}
	cmd := &cobra.Command{}
	cmd.SetErr(h.errOut)
	cmd.SetOut(h.out)
	return s, openPlan{e: built.Entry, choices: &built}, cmd
}

func TestCtrlCWhileLookingStopsEveryForwardAndReturnsTheContextError(t *testing.T) {
	h, fwd, _ := multiHarness(t, []runtime.Object{multiService("alpha", "beta", "gamma")})
	s, plan, cmd := choicesPlan(t, h)
	ctx, cancel := context.WithCancel(context.Background())
	h.app.inspect = func(ctx context.Context, address, _ string) portcheck.Report {
		cancel() // Ctrl-C while the ports are being looked at
		<-ctx.Done()
		return portcheck.Report{Address: address, Line: "x"}
	}
	err := h.app.openChoices(ctx, cmd, s, plan)
	if !errors.Is(err, context.Canceled) || strings.Contains(h.errOut.String(), "no single port") {
		t.Fatalf("%v %q", err, h.errOut.String())
	}
	if s.RunningForwards() != 0 || fwd.stops.Load() != int32(fwd.starts) || len(h.br.opened) != 0 {
		t.Fatalf("%d running, %d stops of %d starts, %v", s.RunningForwards(), fwd.stops.Load(), fwd.starts, h.br.opened)
	}
}

// failingForwarder brings every forward up except the one for the port named failOn, which cannot start.
type failingForwarder struct {
	*manyForwarder
	failOn string
}

func (f failingForwarder) Start(ctx context.Context, spec forward.Spec) (forward.Handle, error) {
	if string(spec.RemotePort) == f.failOn {
		return nil, errors.New("boom")
	}
	return f.manyForwarder.Start(ctx, spec)
}

func TestAPortThatCannotBeForwardedIsListedAndNoForwardIsLeftRunning(t *testing.T) {
	h, fwd, _ := multiHarness(t, []runtime.Object{multiService("alpha", "beta", "gamma")})
	s, plan, cmd := choicesPlan(t, h)
	s.Forwarder = failingForwarder{fwd, "beta"}
	err := h.app.openChoices(context.Background(), cmd, s, plan)
	if err == nil || !strings.Contains(err.Error(), passPort) {
		t.Fatal(err)
	}
	if !strings.Contains(h.errOut.String(), "port 1001 (beta): could not forward: boom") {
		t.Fatalf("%q", h.errOut.String())
	}
	if s.RunningForwards() != 0 || fwd.stops.Load() != 2 {
		t.Fatalf("%d running, %d stops", s.RunningForwards(), fwd.stops.Load())
	}
}

func TestPortsNotFinishedByTheDeadlineAreReportedAsNoAnswer(t *testing.T) {
	old := lookLimit
	lookLimit = 150 * time.Millisecond
	t.Cleanup(func() { lookLimit = old })
	var names []string
	for i := 0; i < 2*maxConcurrentProbes; i++ { // the second eight are never started: the first eight hold every slot
		names = append(names, "p"+strconv.Itoa(i))
	}
	h, fwd, _ := multiHarness(t, []runtime.Object{multiService(names...)})
	s, plan, cmd := choicesPlan(t, h)
	h.app.inspect = func(ctx context.Context, address, _ string) portcheck.Report {
		<-ctx.Done()
		return portcheck.Report{Address: address, Line: "late"}
	}
	start := time.Now()
	err := h.app.openChoices(context.Background(), cmd, s, plan)
	if err == nil || !strings.Contains(err.Error(), passPort) || time.Since(start) > 2*time.Second {
		t.Fatalf("%v after %v", err, time.Since(start))
	}
	if got := strings.Count(h.errOut.String(), ": no answer within the time limit"); got != len(names) {
		t.Fatalf("%d of %d ports say no answer: %q", got, len(names), h.errOut.String())
	}
	if s.RunningForwards() != 0 || fwd.stops.Load() != int32(fwd.starts) {
		t.Fatalf("%d running, %d stops of %d starts", s.RunningForwards(), fwd.stops.Load(), fwd.starts)
	}
}
