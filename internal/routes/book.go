package routes

import (
	"context"
	"sync"

	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"

	"github.com/kubemoot/kubectl-deck/internal/safego"
)

// MaxChecks is how many entries are looked at at once.
const MaxChecks = 6

// Job is one entry to find the routes of: Key is how the caller looks the result up again.
type Job struct {
	Key   string
	Query Query
	// Probe says whether a request may be sent to the address of a route. It is the caller's link-check rule: deck sends a
	// request only to loopback addresses and the person's own links, never to a host a cluster object names, unless the settings say all. Nil allows none, so a route is
	// found and shown but never looked at.
	Probe func(address string) bool
}

// Book finds and checks the routes of many entries, keeps what it found for the run, and tells the caller as each result
// arrives. It is safe for concurrent use. Reset forgets everything, and any look still running when it is called drops its
// answers.
type Book struct {
	dynamic dynamic.Interface
	client  kubernetes.Interface
	probe   Probe

	mu     sync.Mutex
	finder *Finder
	found  map[string]Found
	gen    int
}

// NewBook returns a Book that reads the cluster through the clients and looks at routes with probe (nil: the real look).
func NewBook(dyn dynamic.Interface, client kubernetes.Interface, probe Probe) *Book {
	return &Book{dynamic: dyn, client: client, probe: probe, finder: NewFinder(dyn, client), found: map[string]Found{}}
}

// Reset forgets what the run found and the lists it read, so the next Run reads the cluster again.
func (b *Book) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.finder, b.found = NewFinder(b.dynamic, b.client), map[string]Found{}
	b.gen++
}

// Lookup is what the run has found for the key so far: the routes, each with its result when it is in.
func (b *Book) Lookup(key string) (Found, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	f, ok := b.found[key]
	results := make([]Result, len(f.Results))
	for i, r := range f.Results {
		results[i] = r.Clean()
	}
	f.Results = results
	return f, ok
}

// Run finds and checks the routes of every job, at most MaxChecks entries at a time, and returns when all are done or the
// context ends. notify is called each time a result changes; it may be nil, and it is called without a lock held.
func (b *Book) Run(ctx context.Context, jobs []Job, notify func()) {
	b.mu.Lock()
	finder, gen := b.finder, b.gen
	b.mu.Unlock()
	var wg sync.WaitGroup
	slots := make(chan struct{}, MaxChecks)
	for _, j := range jobs {
		wg.Add(1)
		safego.Go(func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			b.one(ctx, finder, gen, j, notify)
		})
	}
	wg.Wait()
}

// one finds the routes of a job and checks them one after the other, keeping each result as it comes.
func (b *Book) one(ctx context.Context, finder *Finder, gen int, j Job, notify func()) {
	results := finder.Find(ctx, j.Query)
	checker := Checker{Probe: b.probe, Finder: finder}
	b.set(gen, j.Key, Found{Results: results, Done: len(results) == 0}, notify)
	for i := range results {
		if ctx.Err() != nil {
			return
		}
		results[i] = checker.Check(ctx, results[i].Route, j.Probe != nil && j.Probe(results[i].URL))
		b.set(gen, j.Key, Found{Results: results, Done: i == len(results)-1}, notify)
	}
}

// set keeps the result unless the Book was reset since the run began.
func (b *Book) set(gen int, key string, f Found, notify func()) {
	f.Results = append([]Result(nil), f.Results...)
	b.mu.Lock()
	current := gen == b.gen
	if current {
		b.found[key] = f
	}
	b.mu.Unlock()
	if current && notify != nil {
		notify()
	}
}

// Dynamic is the dynamic client the book reads through.
func (b *Book) Dynamic() dynamic.Interface { return b.dynamic }
