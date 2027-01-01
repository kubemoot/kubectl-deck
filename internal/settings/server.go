// Package settings is the settings web page: a local server that edits the settings file in a browser. The file
// can name commands deck runs, so everything here is built so that nothing but the person, in the browser deck opened
// for them, can drive it: it listens on loopback only, every route sits behind one guard (the Host, session cookie,
// Origin and CSRF checks in guard.go), and a command is never written from the browser alone.
package settings

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/loopback"
	"github.com/kubemoot/kubectl-deck/internal/safego"
)

// DefaultIdle is how long the server runs with no request before it exits. It is a safety net: the normal ways to stop
// are the page closing (see Grace) and a page that never opened (see FirstPage).
const DefaultIdle = 2 * time.Hour

const (
	// FirstPage is how long a launched page has to connect before the server gives up on it.
	FirstPage = 60 * time.Second
	// Grace is how long the server waits for a page to come back after the last one disconnects; a reload reconnects
	// well within it.
	Grace = 10 * time.Second
)

// State is what the server knows about the browser page, for the status line.
type State int

// The states a server reports, in the order a page goes through them.
const (
	// StateWaiting means a page was launched and none has connected yet.
	StateWaiting State = iota + 1
	// StateOpen means at least one page is connected.
	StateOpen
	// StateGone means the last page closed and did not come back within Grace; the server stopped.
	StateGone
	// StateNotOpened means no page connected within FirstPage of the launch; the server stopped.
	StateNotOpened
)

const (
	tokenBytes  = 32 // 256 bits
	maxSessions = 16
	maxTokens   = 16
	// maxStreams is how many pages may hold an event stream open at once.
	maxStreams   = 8
	readTimeout  = 30 * time.Second
	headTimeout  = 10 * time.Second
	shutdownWait = 500 * time.Millisecond
)

// Options are what a server needs from deck.
type Options struct {
	Store config.Store
	// Discovered is what the cluster gave, so any of it can be overridden in one click.
	Discovered []entry.Entry
	// DiscoveredFn, when set, gives what the cluster gives now, which changes when deck switches context; it is used in
	// place of Discovered.
	DiscoveredFn func() []entry.Entry
	// Contexts are the names of the kubeconfig's contexts, for "Show in" and the viewed context; Pinned is the one deck
	// runs in, and Current, when set, says which that is now (it changes when deck switches context).
	Contexts []string
	Pinned   string
	Current  func() string
	// Refused is told the technical reason of each refused request, for deck's terminal; the browser gets a friendly page.
	Refused func(why string)
	// SkinInUse names the skin a "skin" setting gives now, one line each; nil says nothing.
	SkinInUse func(setting string) []string
	// Getenv reads the environment, to say when KUBECTL_DECK_NO_CLIPBOARD decides over the file; nil says nothing.
	Getenv func(string) string
	// Skins, when set, lists the skins a name chooses, for the choice and its swatches.
	Skins func() []SkinChoice
	// Clock is the time source for the idle shutdown; nil is the system clock.
	Clock Clock
	// Idle is the idle time before the server exits; zero is DefaultIdle.
	Idle time.Duration
}

// Server is one settings server. There is one per deck process.
type Server struct {
	opts  Options
	clock Clock
	idle  time.Duration

	// prefix is the random path every route lives under, "/s-<128 random bits>", and cookie is the name of the session
	// cookie, with a random suffix. A cookie is sent only for its Path, so no other server on 127.0.0.1 receives it.
	prefix string
	cookie string

	mu       sync.Mutex
	listener net.Listener
	srv      *http.Server
	port     int
	tokens   map[[sha256.Size]byte]*token
	sessions map[string]*session
	last     time.Time
	waiting  []*Pending
	view     string                     // the context the person chose to view; empty follows deck
	watchers map[chan struct{}]struct{} // open pages, told when a waiting change is answered
	started  bool
	seq      uint64 // counts the sessions made
	stopped  bool   // set under mu when Close begins; a token is never registered after it

	// conns counts the connected pages (open /events streams). awaiting is true from a launch until a page connects;
	// deadline is when the server gives up on the page (zero while a page is connected or none was launched).
	conns    int
	awaiting bool
	deadline time.Time
	final    State

	mux     *http.ServeMux
	pending chan *Pending
	saved   chan struct{}
	done    chan struct{}
	closing chan struct{}
	nudge   chan struct{}
	states  chan State
	stop    sync.Once
}

type session struct {
	csrf string
	born uint64 // the order sessions were made in, so the oldest is the one dropped at the limit
}

// token is one one-time address. Its release function runs once, when the token is redeemed, dropped or the server
// stops: it removes whatever carried the address to the browser.
type token struct {
	// landing is the page the address leads to once redeemed, below the prefix; empty is the front page.
	landing  string
	mu       sync.Mutex
	release  func()
	finished bool
}

// done marks the token finished and runs its release function, if it has one yet.
func (t *token) done() {
	t.mu.Lock()
	t.finished = true
	r := t.release
	t.release = nil
	t.mu.Unlock()
	if r != nil {
		r()
	}
}

// setRelease stores the release function, or runs it at once when the token is already finished.
func (t *token) setRelease(r func()) {
	if r == nil {
		return
	}
	t.mu.Lock()
	if t.finished {
		t.mu.Unlock()
		r()
		return
	}
	t.release = r
	t.mu.Unlock()
}

// New builds a server; Start begins listening.
func New(o Options) *Server {
	s := &Server{
		opts: o, clock: o.Clock, idle: o.Idle,
		tokens: map[[sha256.Size]byte]*token{}, sessions: map[string]*session{},
		pending: make(chan *Pending, 16), saved: make(chan struct{}, 1), done: make(chan struct{}), closing: make(chan struct{}),
		nudge: make(chan struct{}, 1), states: make(chan State, 16),
	}
	if s.clock == nil {
		s.clock = systemClock{}
	}
	if s.idle <= 0 {
		s.idle = DefaultIdle
	}
	s.prefix, s.cookie = randomPrefix()
	s.mux = http.NewServeMux()
	s.routes()
	return s
}

// discovered is what the cluster gives now.
func (s *Server) discovered() []entry.Entry {
	if s.opts.DiscoveredFn != nil {
		return s.opts.DiscoveredFn()
	}
	return s.opts.Discovered
}

// current is the context deck is in now.
func (s *Server) current() string {
	if s.opts.Current != nil {
		return s.opts.Current()
	}
	return s.opts.Pinned
}

// viewed is the context the page shows the lists for: the one the person picked at the top, else the one deck is in.
func (s *Server) viewed() string {
	s.mu.Lock()
	v := s.view
	s.mu.Unlock()
	if v != "" {
		return v
	}
	return s.current()
}

// Pending is a command change the browser asked for. It takes effect only when the terminal answers yes.
type Pending struct {
	Name    string
	Command string
	prompt  string
	// base is the file the change was made against.
	base config.Fingerprint
	op   func(*config.File) error
	// replace, when set, is the whole file to write in place of op (the JSON editor).
	replace *config.File
	once    sync.Once
	srv     *Server
	state   string
}

// Pending receives the command changes waiting for the terminal's answer.
func (s *Server) Pending() <-chan *Pending { return s.pending }

// Saved receives a signal after each save, so the text UI reloads the file.
func (s *Server) Saved() <-chan struct{} { return s.saved }

// States receives the changes of what the browser page is doing: waiting for a first connection, open, and the two ways
// it ends. After Done is closed, Final says how the server ended.
func (s *Server) States() <-chan State { return s.states }

// Final is the last state of a stopped server: StateGone, StateNotOpened, or 0 when it stopped for another reason (Quit
// on the page, deck exiting, the idle safety net).
func (s *Server) Final() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.final
}

// Done is closed when the server has stopped.
func (s *Server) Done() <-chan struct{} { return s.done }

// Resolve answers a pending command change: yes writes it, no drops it. A second answer does nothing.
func (p *Pending) Resolve(allow bool) error {
	var err error
	p.once.Do(func() {
		if !allow {
			p.srv.setState(p, "declined in the terminal")
			return
		}
		if err = p.apply(); err != nil {
			p.srv.setState(p, "not saved: "+err.Error())
			return
		}
		p.srv.setState(p, "allowed in the terminal and saved")
		p.srv.notifySaved()
	})
	return err
}

func (s *Server) setState(p *Pending, state string) {
	s.mu.Lock()
	p.state = state
	s.mu.Unlock()
	s.tellPages()
}

// tellPages wakes every open page's event stream, so a page shows the terminal's answer the moment it comes. A page
// that is already awake is not woken twice: the stream sends the current state, not each step.
func (s *Server) tellPages() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.watchers {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

func (s *Server) watch() (chan struct{}, func()) {
	c := make(chan struct{}, 1)
	s.mu.Lock()
	if s.watchers == nil {
		s.watchers = map[chan struct{}]struct{}{}
	}
	s.watchers[c] = struct{}{}
	s.mu.Unlock()
	return c, func() { s.mu.Lock(); delete(s.watchers, c); s.mu.Unlock() }
}

// Start listens on loopback and serves. It is safe to call again: the one server keeps running, and the second call
// does nothing. It returns the address of the page without a token.
func (s *Server) Start(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		return nil
	}
	l, err := loopback.ListenFree()
	if err != nil {
		return err
	}
	s.listener, s.port, s.started = l, l.Addr().(*net.TCPAddr).Port, true
	s.last = s.clock.Now()
	s.srv = &http.Server{Handler: s.secure(s.underPrefix(s.mux)), ReadHeaderTimeout: headTimeout, ReadTimeout: readTimeout}
	safego.Go(func() {
		if err := s.srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.Close()
		}
	})
	safego.Go(func() { s.watchIdle(ctx) })
	safego.Go(func() { s.watchPresence(ctx) })
	return nil
}

// Port is the port the server listens on, or 0 before Start.
func (s *Server) Port() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.port
}

// EntryURL mints a one-time address for the page: http://127.0.0.1:<port>/s/<token>. The first request that uses it
// is given a session; a second use is refused.
func (s *Server) EntryURL() (string, error) {
	address, _, err := s.mint("")
	return address, err
}

// Deliver mints a one-time address and hands it to deliver, which carries it to the browser and returns a release
// function. The server calls release when the address is redeemed, when it is dropped, and when the server stops, so a
// file that held the address never outlives it. When deliver fails the address stays valid, so the caller can show it to
// the person; deliver returns a nil release when it left nothing behind.
func (s *Server) Deliver(deliver func(address string) (release func(), err error)) error {
	return s.DeliverTo(Landing{}, deliver)
}

// Landing says which page an address opens on: a list of the entries in the file or of the discovered ones, with one
// item selected, whose form is in view.
type Landing struct {
	Discovered bool
	Item       string
	// Duplicate opens the new-entry form filled with a copy of Item.
	Duplicate bool
	// Credential and OnlyIn start the override form of a discovered entry with a credential filled in and the entry
	// shown only in one context. Nothing is saved until the person saves the form and answers in the terminal.
	Credential *entry.Credential
	OnlyIn     string
}

func (l Landing) path() string {
	if l.Item == "" {
		return ""
	}
	if l.Duplicate {
		return dupHref(l.Item)
	}
	cat := catEntries
	if l.Discovered {
		cat = catDiscovered
	}
	href := selection{cat: cat}.href(l.Item)
	if c := l.Credential; c != nil && l.Discovered {
		q := url.Values{"cred": {c.Source}, "ns": {c.Namespace}, "sa": {c.ServiceAccount}, "only": {l.OnlyIn}}
		href += "&" + q.Encode()
	}
	return href
}

// DeliverTo is Deliver for an address that opens on the form of one entry.
func (s *Server) DeliverTo(l Landing, deliver func(address string) (release func(), err error)) error {
	address, tok, err := s.mint(l.path())
	if err != nil {
		return err
	}
	s.expectPage()
	release, derr := deliver(address)
	tok.setRelease(release)
	return derr
}

func (s *Server) mint(landing string) (string, *token, error) {
	value, err := randomToken()
	if err != nil {
		return "", nil, err
	}
	t := &token{landing: landing}
	address, dropped, err := s.register(value, t)
	for _, d := range dropped {
		d.done()
	}
	return address, t, err
}

// register stores the token, and returns the tokens it dropped to stay within maxTokens.
func (s *Server) register(value string, t *token) (string, []*token, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return "", nil, errors.New("the settings server has stopped")
	}
	if !s.started {
		return "", nil, errors.New("the settings server is not running")
	}
	var dropped []*token
	if len(s.tokens) >= maxTokens {
		for _, old := range s.tokens {
			dropped = append(dropped, old)
		}
		s.tokens = map[[sha256.Size]byte]*token{}
	}
	s.tokens[sha256.Sum256([]byte(value))] = t
	return "http://" + loopback.SettingsHost(s.port) + s.prefix + "/s/" + value, dropped, nil
}

// expectPage notes that a page was launched: when none is connected, one must connect within FirstPage.
func (s *Server) expectPage() {
	s.mu.Lock()
	if s.conns == 0 {
		s.awaiting = true
		if d := s.clock.Now().Add(FirstPage); d.After(s.deadline) || s.deadline.IsZero() {
			s.deadline = d
		}
	}
	s.report(StateWaiting) // under the lock, so states reach the reader in the order they happened
	s.mu.Unlock()
	s.wake()
}

// connected and disconnected are called by the /events handler as a page's stream opens and closes.
func (s *Server) connected() bool {
	s.mu.Lock()
	if s.conns >= maxStreams {
		s.mu.Unlock()
		return false
	}
	s.conns++
	s.awaiting, s.deadline = false, time.Time{}
	if s.conns == 1 {
		s.report(StateOpen)
	}
	s.mu.Unlock()
	s.wake()
	return true
}

func (s *Server) disconnected() {
	s.mu.Lock()
	s.conns--
	if s.conns == 0 {
		s.deadline = s.clock.Now().Add(Grace)
	}
	s.mu.Unlock()
	s.wake()
}

// report hands a state to the reader without ever blocking the server.
func (s *Server) report(st State) {
	select {
	case s.states <- st:
	default:
	}
}

func (s *Server) wake() {
	select {
	case s.nudge <- struct{}{}:
	default:
	}
}

// watchPresence stops the server when the page is gone for good: a launched page that never connected within
// FirstPage, or a last page that did not come back within Grace. It waits on the state (a connect, a disconnect, a
// launch) and on the clock only for the deadline the state sets.
func (s *Server) watchPresence(ctx context.Context) {
	for {
		s.mu.Lock()
		deadline, now := s.deadline, s.clock.Now()
		s.mu.Unlock()
		var timer <-chan time.Time
		if !deadline.IsZero() {
			timer = s.clock.After(deadline.Sub(now))
		}
		select {
		case <-ctx.Done():
			s.Close()
			return
		case <-s.done:
			return
		case <-s.nudge:
		case <-timer:
			if s.expire() {
				return
			}
		}
	}
}

// expire stops the server when the deadline has passed with no page connected, and reports whether it did.
func (s *Server) expire() bool {
	s.mu.Lock()
	due := s.conns == 0 && !s.deadline.IsZero() && !s.clock.Now().Before(s.deadline)
	final := StateGone
	if s.awaiting {
		final = StateNotOpened
	}
	if due {
		s.final = final
	}
	s.mu.Unlock()
	if due {
		s.report(final)
		s.Close()
	}
	return due
}

// touch records activity, which resets the idle clock.
func (s *Server) touch() {
	s.mu.Lock()
	s.last = s.clock.Now()
	s.mu.Unlock()
}

// watchIdle stops the server after the idle time with no request. It waits on the clock, and on a wake it checks the
// state: a request since the timer began postpones the stop.
func (s *Server) watchIdle(ctx context.Context) {
	wait := s.idle
	for {
		select {
		case <-ctx.Done():
			s.Close()
			return
		case <-s.done:
			return
		case <-s.clock.After(wait):
		}
		s.mu.Lock()
		idle := s.clock.Now().Sub(s.last)
		s.mu.Unlock()
		if idle >= s.idle {
			s.Close()
			return
		}
		wait = s.idle - idle
	}
}

// Close stops the server: the listener closes, sessions and tokens are forgotten, and Done is closed.
func (s *Server) Close() {
	s.stop.Do(func() {
		close(s.closing)
		s.mu.Lock()
		srv := s.srv
		tokens := s.tokens
		s.stopped = true // under the same lock that takes the tokens: a register either lands in them or is refused
		s.tokens, s.sessions = map[[sha256.Size]byte]*token{}, map[string]*session{}
		s.mu.Unlock()
		for _, t := range tokens {
			t.done()
		}
		if srv != nil {
			ctx, cancel := context.WithTimeout(context.Background(), shutdownWait)
			defer cancel()
			if srv.Shutdown(ctx) != nil {
				_ = srv.Close()
			}
		}
		close(s.done)
	})
}

func (s *Server) notifySaved() {
	select {
	case s.saved <- struct{}{}:
	default:
	}
}

// prefixBytes is the random part of the path prefix: 128 bits.
const prefixBytes = 16

// randomPrefix makes the path prefix and the cookie name of one server. A failed random source is fatal: the prefix is
// what keeps another local program from guessing where the page is.
func randomPrefix() (prefix, cookie string) {
	raw := make([]byte, prefixBytes+cookieSuffixBytes)
	if _, err := rand.Read(raw); err != nil {
		panic("no randomness for the settings address")
	}
	return "/s-" + hex.EncodeToString(raw[:prefixBytes]), cookieBase + "_" + hex.EncodeToString(raw[prefixBytes:])
}

// underPrefix serves only the paths under the server's random prefix, with the prefix removed for the routes; every
// other path is a plain 404, so a program that probes the port finds nothing to guess at.
func (s *Server) underPrefix(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, s.prefix+"/") {
			http.NotFound(w, r)
			return
		}
		http.StripPrefix(s.prefix, next).ServeHTTP(w, r)
	})
}

func randomToken() (string, error) {
	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// addr is host:port of the listener, for tests and for the page address.
func (s *Server) addr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return loopback.SettingsHost(s.port)
}

// apply writes the held change if the file is still the one it was made against.
func (p *Pending) apply() error {
	if p.replace != nil {
		return p.srv.opts.Store.ReplaceIfUnchanged(p.base, p.replace)
	}
	return p.srv.opts.Store.UpdateIfUnchanged(p.base, p.op)
}
