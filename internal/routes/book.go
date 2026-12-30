package routes

import (
	"context"
	"sync"

	"k8s.io/client-go/dynamic"

	"github.com/kubemoot/kubectl-deck/internal/kube"
	"github.com/kubemoot/kubectl-deck/internal/portcheck"
)

// MaxChecks is how many entries the caller looks at at once.
const MaxChecks = 6

// Job is one entry to find the routes of: Key is how the caller looks the result up again.
type Job struct {
	Key   string
	Query Query
}

// Book finds and checks the routes of many entries, keeps what it found for the run, and tells the caller as each result
// arrives. It is safe for concurrent use. Reset forgets everything, and any look still running when it is called drops its
// answers.
type Book struct {
	dynamic dynamic.Interface
	client  kube.Client

	mu     sync.Mutex
	finder *Finder
	found  map[string]Found
	gen    int
}

// NewBook returns a Book that reads the cluster through the clients.
func NewBook(dyn dynamic.Interface, client kube.Client) *Book {
	return &Book{dynamic: dyn, client: client, finder: NewFinder(dyn, client), found: map[string]Found{}}
}

// Reset forgets what the run found and the lists it read, so the next Run reads the cluster again.
func (b *Book) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.finder, b.found = NewFinder(b.dynamic, b.client), map[string]Found{}
	b.gen++
}

// Unread are the kinds the run could not read while it looked for the routes of the query's Service.
func (b *Book) Unread(q Query) []Unread {
	b.mu.Lock()
	finder := b.finder
	b.mu.Unlock()
	return finder.Unread(q)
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

// Run is one pass over the entries: it finds their routes and takes the judged results of the look at each. It belongs to the
// Book that began it, and what it delivers after the Book was reset is dropped.
type Run struct {
	book   *Book
	finder *Finder
	gen    int

	mu     sync.Mutex
	routes map[string][]Result
}

// Begin starts a pass over the cluster as it is now.
func (b *Book) Begin() *Run {
	b.mu.Lock()
	defer b.mu.Unlock()
	return &Run{book: b, finder: b.finder, gen: b.gen, routes: map[string][]Result{}}
}

// Find reads the routes of the job from the cluster and keeps them, not yet looked at; notify is called as for Settle. It
// returns them for the caller to look at.
func (r *Run) Find(ctx context.Context, j Job, notify func()) []Route {
	results := r.finder.Find(ctx, j.Query)
	r.mu.Lock()
	r.routes[j.Key] = results
	r.mu.Unlock()
	r.book.set(r.gen, j.Key, Found{Results: results, Done: len(results) == 0}, notify)
	out := make([]Route, len(results))
	for i, res := range results {
		out[i] = res.Route
	}
	return out
}

// Settle keeps the judged result of route i of the key. look is what the look at its address found, or nil when the route
// was not looked at. notify is called each time a result changes, without a lock held; it may be nil.
func (r *Run) Settle(ctx context.Context, key string, i int, look *portcheck.Public, notify func()) {
	r.mu.Lock()
	results := r.routes[key]
	if i < 0 || i >= len(results) {
		r.mu.Unlock()
		return
	}
	route := results[i].Route
	r.mu.Unlock()
	res := Checker{Finder: r.finder}.Check(ctx, route, look)
	r.mu.Lock()
	results[i] = res
	snapshot := append([]Result(nil), results...)
	r.mu.Unlock()
	r.book.set(r.gen, key, Found{Results: snapshot, Done: i == len(snapshot)-1}, notify)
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
