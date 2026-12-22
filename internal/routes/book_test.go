package routes

import (
	"context"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/kubemoot/kubectl-deck/internal/portcheck"
)

func bookWith(t *testing.T, probe Probe, services ...string) (*Book, []Job) {
	t.Helper()
	var objs []*unstructured.Unstructured
	var jobs []Job
	for _, s := range services {
		objs = append(objs, httpRoute(nsMon, s, hosts(s+".example.com"), "", s))
		jobs = append(jobs, Job{Key: s, Query: Query{Namespace: nsMon, Service: s}, Probe: func(string) bool { return true }})
	}
	dyn := dynamicOf()
	for _, o := range objs {
		if _, err := dyn.Resource(sources[0].gvr).Namespace(nsMon).Create(context.Background(), o, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	return NewBook(dyn, nil, probe), jobs
}

func TestBookRunFindsAndChecksEveryJobAndTellsAsResultsCome(t *testing.T) {
	probe := func(_ context.Context, address string) portcheck.Public {
		return page(http.StatusOK, "HTTP 200 for "+address)
	}
	b, jobs := bookWith(t, probe, "a", "b", "c")
	var notes atomic.Int32
	b.Run(context.Background(), jobs, func() { notes.Add(1) })
	for _, j := range jobs {
		found, ok := b.Lookup(j.Key)
		best, has := found.Best()
		if !ok || !found.Done || !has || best.URL != "https://"+j.Key+".example.com" {
			t.Errorf("%s: %+v", j.Key, found)
		}
	}
	if got := notes.Load(); got != int32(2*len(jobs)) {
		t.Errorf("one note when the routes are found and one per route checked: %d", got)
	}
}

func TestBookShowsTheRoutesBeforeTheyAreChecked(t *testing.T) {
	release, seen := make(chan struct{}), make(chan struct{})
	probe := func(context.Context, string) portcheck.Public {
		close(seen)
		<-release
		return page(http.StatusOK, "HTTP 200")
	}
	b, jobs := bookWith(t, probe, "a")
	done := make(chan struct{})
	go func() { b.Run(context.Background(), jobs, nil); close(done) }()
	<-seen
	found, ok := b.Lookup("a")
	if !ok || found.Done || len(found.Results) != 1 || found.Results[0].State() != StateChecking {
		t.Fatalf("while the look is out: %+v", found)
	}
	close(release)
	<-done
	if found, _ := b.Lookup("a"); !found.Done || found.Results[0].State() != StateWorking {
		t.Fatalf("after: %+v", found)
	}
}

func TestBookLooksAtNoMoreThanMaxChecksEntriesAtOnce(t *testing.T) {
	var running, peak atomic.Int32
	release := make(chan struct{})
	probe := func(context.Context, string) portcheck.Public {
		n := running.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		<-release
		running.Add(-1)
		return page(http.StatusOK, "HTTP 200")
	}
	var names []string
	for i := 0; i < 3*MaxChecks; i++ {
		names = append(names, fmt.Sprintf("svc%d", i))
	}
	b, jobs := bookWith(t, probe, names...)
	done := make(chan struct{})
	go func() { b.Run(context.Background(), jobs, nil); close(done) }()
	for running.Load() < int32(MaxChecks) {
		runtime.Gosched()
	}
	close(release)
	<-done
	if peak.Load() != int32(MaxChecks) {
		t.Fatalf("peak %d, want %d", peak.Load(), MaxChecks)
	}
}

func TestBookResetDropsWhatARunStillOutDelivers(t *testing.T) {
	release, seen := make(chan struct{}), make(chan struct{})
	probe := func(context.Context, string) portcheck.Public {
		close(seen)
		<-release
		return page(http.StatusOK, "HTTP 200")
	}
	b, jobs := bookWith(t, probe, "a")
	done := make(chan struct{})
	go func() { b.Run(context.Background(), jobs, nil); close(done) }()
	<-seen
	b.Reset()
	close(release)
	<-done
	if _, ok := b.Lookup("a"); ok {
		t.Fatal("an answer of a run before the reset was kept")
	}
}

func TestBookUnderConcurrentRunsLookupsAndResets(t *testing.T) {
	probe := func(context.Context, string) portcheck.Public { return page(http.StatusOK, "HTTP 200") }
	b, jobs := bookWith(t, probe, "a", "b", "c", "d")
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(3)
		go func() { defer wg.Done(); b.Run(context.Background(), jobs, func() {}) }()
		go func() {
			defer wg.Done()
			for _, j := range jobs {
				b.Lookup(j.Key)
			}
		}()
		go func() { defer wg.Done(); b.Reset() }()
	}
	wg.Wait()
}

func TestBookRunStopsWhenTheContextEnds(t *testing.T) {
	var calls atomic.Int32
	probe := func(context.Context, string) portcheck.Public { calls.Add(1); return page(http.StatusOK, "HTTP 200") }
	b, jobs := bookWith(t, probe, "a", "b")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	b.Run(ctx, jobs, nil)
	if calls.Load() != 0 {
		t.Fatalf("%d looks after the context ended", calls.Load())
	}
}

func TestBookNeverLooksAtARouteItsJobDoesNotAllow(t *testing.T) {
	var calls atomic.Int32
	probe := func(context.Context, string) portcheck.Public { calls.Add(1); return page(http.StatusOK, "HTTP 200") }
	b, jobs := bookWith(t, probe, "a", "b")
	jobs[0].Probe = nil
	jobs[1].Probe = func(string) bool { return false }
	b.Run(context.Background(), jobs, nil)
	for _, j := range jobs {
		found, _ := b.Lookup(j.Key)
		if _, ok := found.Best(); ok || len(found.Results) != 1 || found.Results[0].State() != StateSkipped || !found.Done {
			t.Errorf("%s: %+v", j.Key, found)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("%d requests were sent", calls.Load())
	}
}

func TestBookHandsOutNothingThatCanMoveTheCursorOrRewriteTheScreen(t *testing.T) {
	const raw = "\x1b[2Jpods\x07 not\nready"
	probe := func(context.Context, string) portcheck.Public {
		p := page(http.StatusOK, "HTTP 200")
		p.Cert = &portcheck.Cert{Issuer: raw, NotAfter: clock.Add(90 * 24 * time.Hour)}
		return p
	}
	b, jobs := bookWith(t, probe, "a")
	b.Run(context.Background(), jobs, nil)
	found, _ := b.Lookup("a")
	for _, r := range found.Results {
		for _, s := range append(append([]string{r.Object, r.URL, r.Login}, r.Hosts...), r.Notes...) {
			if strings.ContainsAny(s, "\x1b\x07\n") {
				t.Errorf("a control character reached a caller: %q", s)
			}
		}
	}
	if got := (Result{Route: Route{Object: raw, Facts: []string{raw}}, Notes: []string{raw}}).Clean(); strings.ContainsAny(got.Object+got.Facts[0]+got.Notes[0], "\x1b\x07\n") {
		t.Errorf("Clean left a control character: %+v", got)
	}
}
