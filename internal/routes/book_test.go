package routes

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/kubemoot/kubectl-deck/internal/portcheck"
)

func bookWith(t *testing.T, services ...string) (*Book, []Job) {
	t.Helper()
	var jobs []Job
	dyn := dynamicOf()
	for _, s := range services {
		jobs = append(jobs, Job{Key: s, Query: Query{Namespace: nsMon, Service: s}})
		if _, err := dyn.Resource(sources[0].gvr).Namespace(nsMon).Create(context.Background(), httpRoute(nsMon, s, hosts(s+".example.com"), "", s), metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	return NewBook(dyn, nil), jobs
}

// answerWith is the look at every address: the same answer, and a count of the looks.
func answerWith(p portcheck.Public, n *atomic.Int32) func(string) *portcheck.Public {
	return func(string) *portcheck.Public {
		if n != nil {
			n.Add(1)
		}
		return &p
	}
}

// runAll is what the controller does: find the routes of each job, then look at each and settle it.
func runAll(ctx context.Context, b *Book, jobs []Job, look func(string) *portcheck.Public, notify func()) {
	run := b.Begin()
	for _, j := range jobs {
		for i, r := range run.Find(ctx, j, notify) {
			if ctx.Err() != nil {
				return
			}
			run.Settle(ctx, j.Key, i, look(r.URL), notify)
		}
	}
}

func TestBookFindsAndSettlesEveryJobAndTellsAsResultsCome(t *testing.T) {
	b, jobs := bookWith(t, "a", "b", "c")
	var notes atomic.Int32
	runAll(context.Background(), b, jobs, answerWith(page(http.StatusOK, "HTTP 200"), nil), func() { notes.Add(1) })
	for _, j := range jobs {
		found, ok := b.Lookup(j.Key)
		best, has := found.Best()
		if !ok || !found.Done || !has || best.URL != "https://"+j.Key+".example.com" {
			t.Errorf("%s: %+v", j.Key, found)
		}
	}
	if got := notes.Load(); got != int32(2*len(jobs)) {
		t.Errorf("one note when the routes are found and one per route settled: %d", got)
	}
}

func TestBookShowsTheRoutesBeforeTheyAreSettled(t *testing.T) {
	b, jobs := bookWith(t, "a")
	run := b.Begin()
	found := run.Find(context.Background(), jobs[0], nil)
	if len(found) != 1 {
		t.Fatalf("%v", found)
	}
	if got, ok := b.Lookup("a"); !ok || got.Done || len(got.Results) != 1 || got.Results[0].State() != StateChecking {
		t.Fatalf("while the look is out: %+v", got)
	}
	p := page(http.StatusOK, "HTTP 200")
	run.Settle(context.Background(), "a", 0, &p, nil)
	if got, _ := b.Lookup("a"); !got.Done || got.Results[0].State() != StateWorking {
		t.Fatalf("after: %+v", got)
	}
}

func TestBookResetDropsWhatARunStillDelivers(t *testing.T) {
	b, jobs := bookWith(t, "a")
	run := b.Begin()
	run.Find(context.Background(), jobs[0], nil)
	b.Reset()
	p := page(http.StatusOK, "HTTP 200")
	run.Settle(context.Background(), "a", 0, &p, nil)
	if _, ok := b.Lookup("a"); ok {
		t.Fatal("an answer of a run before the reset was kept")
	}
}

func TestBookUnderConcurrentRunsLookupsAndResets(t *testing.T) {
	b, jobs := bookWith(t, "a", "b", "c", "d")
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(3)
		go func() {
			defer wg.Done()
			runAll(context.Background(), b, jobs, answerWith(page(http.StatusOK, "HTTP 200"), nil), func() {})
		}()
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

func TestBookSettlesARouteNotLookedAtAsSkippedAndKeepsItsFacts(t *testing.T) {
	b, jobs := bookWith(t, "a")
	runAll(context.Background(), b, jobs, func(string) *portcheck.Public { return nil }, nil)
	found, _ := b.Lookup("a")
	if _, ok := found.Best(); ok || len(found.Results) != 1 || found.Results[0].State() != StateSkipped || !found.Done {
		t.Errorf("%+v", found)
	}
	run := b.Begin()
	run.Settle(context.Background(), "a", 5, nil, nil) // a route that is not there changes nothing
}

func TestBookHandsOutNothingThatCanMoveTheCursorOrRewriteTheScreen(t *testing.T) {
	const raw = "\x1b[2Jpods\x07 not\nready"
	p := page(http.StatusOK, "HTTP 200")
	p.Cert = &portcheck.Cert{Issuer: raw, NotAfter: clock.Add(90 * 24 * time.Hour)}
	b, jobs := bookWith(t, "a")
	runAll(context.Background(), b, jobs, answerWith(p, nil), nil)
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
