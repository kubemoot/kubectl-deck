// Package session runs deck against the pinned cluster: it loads the menu (discovery merged with the
// settings file), opens entries (a forward, the credential, the browser) and keeps the forwards
// it started. The command line and the text UI both call it, and so will a web UI, so the order of
// steps lives in one place.
package session

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/auth"
	"github.com/kubemoot/kubectl-deck/internal/cluster"
	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/discovery"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/loginproxy"
	"github.com/kubemoot/kubectl-deck/internal/loopback"
	"github.com/kubemoot/kubectl-deck/internal/pages"
	"github.com/kubemoot/kubectl-deck/internal/portholder"
	"github.com/kubemoot/kubectl-deck/internal/safego"
)

const noPodBecameReady = "no pod became ready"

// OpenTimeout is the safety net for a forward that never becomes ready; the normal path ends when the
// forward reports up or lost.
const OpenTimeout = 2 * time.Minute

// Opener opens a link in a browser.
type Opener interface {
	Open(ctx context.Context, link string) error
}

// PageChecker says what is wrong with a page just opened, or "" when nothing is.
type PageChecker interface {
	// Answer is the status the address answers and where a redirect points.
	Answer(ctx context.Context, address string) (int, *url.URL)
}

// Session is deck running against one pinned cluster.
type Session struct {
	Pin       *cluster.Pinned
	Store     config.Store
	Discover  func(ctx context.Context, req discovery.Request) discovery.Result
	Forwarder forward.Forwarder
	// Proxy serves a page through the Kubernetes API's service proxy, for an entry that asks for it (via proxy) and as
	// the fallback when the cluster refuses the port-forward; nil means this session has none.
	Proxy forward.Forwarder
	Locks lock.Store
	Auth  func(e entry.Entry) auth.Authenticator
	// PortFree says whether a local port can be bound now; nil uses the real check. Tests replace it.
	PortFree func(port int) bool
	Browser  Opener
	// Pages checks a page opened through a forward; nil does not check.
	Pages PageChecker
	// Namespaces are the namespaces named on the command line (-n).
	Namespaces []string
	// Connect connects to a kubeconfig context for Switch; nil means the session cannot switch.
	Connect func(ctx context.Context, contextName string) (*Connection, error)
	// PortHolder says what holds a local port deck wanted; nil looks at deck's own lock records only.
	PortHolder func(ctx context.Context, port int) portholder.Holder
	// Terminal names the terminal this deck runs in, recorded with each forward so another deck can say whose it is.
	Terminal string
	// ClearCopy clears the clipboard when it still holds a credential this deck copied; nil when none is tracked.
	ClearCopy func(ctx context.Context) bool
	// HonorStart makes an entry with start on-first-use bind its port and forward only on the first connection. It is set
	// where deck starts a forward that nobody has opened yet: up and a run with no browser.
	HonorStart bool
	// OnWait is told what an open waits for, each time that changes; nil when nobody asks.
	OnWait func(note string)

	mu sync.Mutex
	// label is the cluster's policy label, read once for the context; labelMu guards it, apart from mu, since a read
	// takes a request.
	labelMu sync.Mutex
	label   labelRead
	// waiting is what the open in progress waits for.
	waiting string
	// switched is true once Switch changed the context.
	switched bool
	running  map[string]*started
	// stopWatch ends the watch for stop requests, which runs while this deck has held a forward; stopNotes are the
	// forwards other terminals stopped, not yet told.
	stopWatch context.CancelFunc
	stopDone  <-chan struct{}
	// serving is held while requests are served; used are the nonces of those obeyed, each good once.
	serving   sync.Mutex
	used      map[string]bool
	stopNotes []StopNote
	changes   chan struct{}
}

type started struct {
	handle forward.Handle
	held   *lock.Held
	// cluster is the identity of the cluster the forward goes into, so a forward left running after a switch of
	// context can be told from the forwards of the current cluster.
	cluster string
	// note says why the forward is not on the usual port; empty when it is.
	note string
	// pod is the pod the person chose for this run; empty follows the target to a Ready pod.
	pod string
	// record is what other terminals read, rewritten when the forward moves to another pod. It is shared by every handle
	// that holds the same lock, so what was written last is known after a restart.
	record *podRecord
	// logins are the header logins in front of this forward, by entry name; they end with it.
	logins map[string]*loginproxy.Proxy
}

// Connection is everything that belongs to one pinned cluster: what a switch of context replaces.
type Connection struct {
	Pin       *cluster.Pinned
	Discover  func(ctx context.Context, req discovery.Request) discovery.Result
	Forwarder forward.Forwarder
	Proxy     forward.Forwarder
	Auth      func(e entry.Entry) auth.Authenticator
}

// conn is the current connection, read under the lock so a switch never shows half of itself.
func (s *Session) conn() Connection {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Connection{Pin: s.Pin, Discover: s.Discover, Forwarder: s.Forwarder, Proxy: s.Proxy, Auth: s.Auth}
}

// Identified is the current connection with the cluster's identity read, which every lock key and every entry's cluster
// goes by. Only a session started while the cluster was down has anything to read.
func (s *Session) Identified(ctx context.Context) (Connection, error) {
	c := s.conn()
	pin, err := c.Pin.Identified(ctx)
	if err != nil || pin == c.Pin {
		return c, err
	}
	s.mu.Lock()
	if s.Pin == c.Pin { // else a switch, or another call, got here first
		s.Pin = pin
	}
	s.mu.Unlock()
	return s.conn(), nil
}

// Current is the cluster the session is pinned to now.
func (s *Session) Current() *cluster.Pinned { return s.conn().Pin }

// ErrNoSwitch says this session cannot change context: the command that made it gave no way to connect.
var ErrNoSwitch = errors.New("this session cannot switch context")

// Switch pins the session to another kubeconfig context for the rest of the run. It connects first, and changes nothing
// when the connection fails, so a context that cannot be reached leaves the session as it was. The forwards of the old
// context keep running: switching never stops them, and switching back finds them still up. deck never writes the
// kubeconfig, so its current context is not touched.
func (s *Session) Switch(ctx context.Context, name string) (*cluster.Pinned, error) {
	if s.Connect == nil {
		return nil, ErrNoSwitch
	}
	if cur := s.Current(); cur != nil && cur.Context == name {
		return cur, nil
	}
	c, err := s.Prepare(ctx, name)
	if err != nil {
		return nil, err
	}
	s.Commit(c)
	return c.Pin, nil
}

// Prepare connects to a context and changes nothing in the session, so the caller can build everything the switch
// needs, and commit it only when that succeeds. The current context returns the current connection.
func (s *Session) Prepare(ctx context.Context, name string) (*Connection, error) {
	if s.Connect == nil {
		return nil, ErrNoSwitch
	}
	if cur := s.conn(); cur.Pin != nil && cur.Pin.Context == name {
		return &cur, nil
	}
	return s.Connect(ctx, name)
}

// Commit makes the connection the session's own, as the switch to its context.
func (s *Session) Commit(c *Connection) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.Pin == s.Pin {
		return
	}
	s.Pin, s.Discover, s.Forwarder, s.Proxy, s.Auth = c.Pin, c.Discover, c.Forwarder, c.Proxy, c.Auth
	s.switched = true
	s.Namespaces = nil // -n named a namespace of the context deck started in
}

// Switched says whether this run changed context after it started.
func (s *Session) Switched() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.switched
}

// ClearCopied empties the clipboard when it still holds a credential this deck copied, and says whether it did. Called
// on a switch of context, so a credential of the old cluster cannot be pasted into the new one.
func (s *Session) ClearCopied(ctx context.Context) bool {
	return s.ClearCopy != nil && s.ClearCopy(ctx)
}

// OtherForwards counts the forwards this deck started that go into a cluster other than the current one.
func (s *Session) OtherForwards() int {
	here := s.Current().Identity
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, st := range s.running {
		if st.cluster != here {
			n++
		}
	}
	return n
}

// Menu is what Load found.
type Menu struct {
	Entries []entry.Entry
	// Discovered is what the cluster gave, kept so a change to the file re-merges without asking the cluster again.
	Discovered []entry.Entry
	// Incomplete says Discovered may lack entries, so nothing is said about names no entry has.
	Incomplete bool
	// Notes say why the menu may be shorter than expected, or what to be careful about.
	Notes []string
	// SettingsNotes say what of the shared files and overrides is not applied; they are apart from Notes so each view
	// can keep them short.
	SettingsNotes []string
	File          *config.File
	// found are the notes the cluster and the identity gave; Notes adds what the file says (a page naming a group no
	// entry has), recomputed when the file is reloaded.
	found []string
}

// setNotes builds Notes from the found notes and the file's page warnings, and SettingsNotes from what the file and
// the shared files give that is not applied, in the context.
func (m *Menu) setNotes(context string) {
	m.Notes = append(append([]string(nil), m.found...), pages.Warnings(m.File, groupsOf(m.Entries))...)
	m.SettingsNotes = m.File.SharedNotes(m.Discovered)
	if !m.Incomplete {
		m.SettingsNotes = append(m.SettingsNotes, m.File.UnmatchedNotes(m.Discovered, context)...)
	}
}

// Load discovers the cluster's entries and merges them with the settings file.
func (s *Session) Load(ctx context.Context) (*Menu, error) {
	c := s.conn()
	return s.load(ctx, c, s.Namespaces)
}

// LoadFor builds the menu of a connection that is not committed yet. -n named namespaces of the context deck started
// in, so another context has none.
func (s *Session) LoadFor(ctx context.Context, c *Connection) (*Menu, error) {
	if cur := s.conn(); c.Pin == cur.Pin {
		return s.load(ctx, cur, s.Namespaces)
	}
	return s.load(ctx, *c, nil)
}

func (s *Session) load(ctx context.Context, c Connection, namespaces []string) (*Menu, error) {
	file, err := s.Store.Load()
	if err != nil {
		return nil, err
	}
	res := c.Discover(ctx, discovery.Request{Namespaces: scope(file, c.Pin.Namespace, namespaces), Catalog: file.CatalogEnabled()})
	m := &Menu{Entries: config.Visible(file.Merge(res.Entries, c.Pin.Context)), Discovered: res.Entries, File: file, found: res.Notes, Incomplete: res.Incomplete || len(namespaces) > 0}
	if c.Pin.IdentityNote != "" {
		m.found = append(m.found, c.Pin.IdentityNote)
	}
	m.setNotes(c.Pin.Context)
	return m, nil
}

// Reload re-reads the settings file and merges it with the discovery already done.
func (s *Session) Reload(m *Menu) error {
	file, err := s.Store.Load()
	if err != nil {
		return err
	}
	m.File = file
	m.Entries = config.Visible(file.Merge(m.Discovered, s.Current().Context))
	m.setNotes(s.Current().Context)
	return nil
}

// scope lists the namespaces to read when the person cannot list them all: -n, the context's namespace
// and the namespaces the settings file names.
func scope(f *config.File, current string, named []string) []string {
	set := map[string]bool{current: true}
	for _, n := range named {
		set[n] = true
	}
	for _, e := range f.Entries {
		set[e.Namespace] = true
	}
	delete(set, "")
	out := make([]string, 0, len(set))
	for n := range set {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Opened is the outcome of opening an entry.
type Opened struct {
	// PageNote says the page answered 404 when it did, and is empty otherwise.
	PageNote string
	// URL is the address that was opened, empty for a command.
	URL string
	// Hint says what deck did for the login; it never holds a credential.
	Hint string
	// ClusterLabel is what the cluster says it is, for the line that says what was opened; "" when it says nothing.
	ClusterLabel string
	// NoLogin is true when the entry has no credential, so nothing was copied and the clipboard may still hold a
	// credential for something else.
	NoLogin bool
	// Warning says what did not work and did not stop the open.
	Warning string
	// Reused is true when a forward from another terminal was used.
	Reused bool
	// Command is the argument array to run, for a command entry; the caller runs it.
	Command []string
	// Held is true when this deck now keeps a forward running for the entry.
	Held bool
	// PortNote says the usual local port was busy and another was taken; it is empty otherwise.
	PortNote string
	// Probe is the line a Gate said about the forwarded port; empty without a Gate.
	Probe string
	// NotOpened is true when a Gate said not to open the browser; the forward is then held, and Address is where it
	// answers. URL is empty.
	NotOpened bool
	// NoBrowser is true when NotOpened because the menu runs with --no-browser.
	NoBrowser bool
	// Address is the address of the forward when NotOpened.
	Address string
	// ViaNote says in a plain sentence that the page is served through the service proxy and why, when it is by
	// fallback (the cluster refused the port-forward) or another terminal's forward was used in place of the way asked.
	ViaNote string
	// Proxied is true when the page is served through the Kubernetes API's service proxy, however that was chosen.
	Proxied bool
	// Pod is the pod the forward is connected to, when it is known.
	Pod string
	// Unused is true when the forward waits for its first use, so deck must not connect to it itself.
	Unused bool
}

// dropNoLogin forgets the "no login" line: it is noise when nothing was opened to sign in to.
func (o *Opened) dropNoLogin() {
	if o.NoLogin {
		o.Hint, o.NoLogin = "", false
	}
}

// Gate looks at a forwarded address before the browser opens it.
type Gate func(ctx context.Context, link string) Verdict

// Verdict is what a Gate decided: whether to open, the address to open (empty keeps the original), and a line saying why.
type Verdict struct {
	Open   bool
	Link   string
	Report string
}

// Open opens an entry.
func (s *Session) Open(ctx context.Context, e entry.Entry) (Opened, error) {
	return s.OpenGated(ctx, e, nil)
}

// OpenGated opens an entry; a forward is first shown to the gate, which may change the address or keep the browser
// closed. A nil gate opens as Open does.
func (s *Session) OpenGated(ctx context.Context, e entry.Entry, gate Gate) (Opened, error) {
	if e.Disabled != "" {
		return Opened{}, fmt.Errorf("%s cannot be opened: %s", e.Name, e.Disabled)
	}
	c, err := s.connFor(ctx, e)
	if err != nil {
		return Opened{}, err
	}
	if e.Cluster != "" && e.Cluster != c.Pin.Identity {
		return Opened{}, errors.New("the entry was discovered on a different cluster than the one deck is pinned to")
	}
	switch e.Kind {
	case entry.KindCommand:
		return Opened{Command: e.Argv}, nil
	case entry.KindURL:
		return s.openLink(ctx, c, e, e.URL, Opened{}, nil)
	case entry.KindForward:
		return s.openForward(ctx, c, e, gate)
	default:
		return Opened{}, fmt.Errorf("%s has no kind deck can open", e.Name)
	}
}

// ErrHolderStarting says another deck holds the forward and its port does not answer.
var ErrHolderStarting = errors.New("another deck holds this forward but its port does not answer; it may be starting, try again")

// openExisting opens the forward that is up already, in this deck or another. found is false when there is none.
func (s *Session) openExisting(ctx context.Context, c Connection, e entry.Entry, key lock.Key, gate Gate) (Opened, bool, error) {
	if st := s.runningFor(key); st != nil {
		now := st.handle.Status()
		out, err := s.openLink(ctx, c, e, forwardURLVia(e, now.LocalPort, now.Via),
			Opened{Held: true, Proxied: now.Via == entry.ViaProxy, Pod: now.Pod, Unused: now.State == forward.Waiting}, gate)
		return out, true, err
	}
	state, info := s.Locks.Inspect(ctx, key)
	switch state {
	case lock.Live:
		out, err := s.reuseForward(ctx, c, e, info, gate)
		return out, true, err
	case lock.NotServing:
		return Opened{}, true, ErrHolderStarting
	}
	return Opened{}, false, nil
}

func (s *Session) openForward(ctx context.Context, c Connection, e entry.Entry, gate Gate) (Opened, error) {
	return s.openOrStart(ctx, c, e, 0, gate)
}

// TakeOver starts this deck's own forward for an entry another deck held, on the local port that deck used when it is
// free, else as any open chooses one. A forward that is held again by now is used as it is.
func (s *Session) TakeOver(ctx context.Context, e entry.Entry, port int, gate Gate) (Opened, error) {
	c, err := s.Identified(ctx)
	if err != nil {
		return Opened{}, err
	}
	return s.openOrStart(ctx, c, e, port, gate)
}

// connFor is the connection an open of the entry uses: identified for a forward, and as it is for a link or a command,
// which need no cluster.
func (s *Session) connFor(ctx context.Context, e entry.Entry) (Connection, error) {
	if e.Kind != entry.KindForward {
		return s.conn(), nil
	}
	return s.Identified(ctx)
}

// openOrStart uses the forward that is up, or starts one; prefer is a local port to take when it is free, 0 for none.
func (s *Session) openOrStart(ctx context.Context, c Connection, e entry.Entry, prefer int, gate Gate) (Opened, error) {
	key := forwardKey(c.Pin.Identity, e)
	if out, found, err := s.openExisting(ctx, c, e, key, gate); found {
		return out, err
	}
	defer s.setWaiting("")
	if err := s.checkBeforeWaiting(ctx, c, e); err != nil {
		return Opened{}, err
	}
	start, want, busy := s.startPort(e, prefer)
	l, err := s.startForward(ctx, c, e, key, start)
	if err != nil && e.LocalPort == 0 && start != 0 && strings.Contains(err.Error(), forward.ErrPortInUse.Error()) {
		// the port was free when checked and taken before the bind (another forward of this command, say): take any free one
		l, err = s.startForward(ctx, c, e, key, 0)
		busy = true
	}
	if err != nil {
		return Opened{}, err
	}
	now := s.Status(e)
	out := Opened{Held: true, ViaNote: l.note, Proxied: l.via == entry.ViaProxy, Pod: now.Pod, Unused: now.State == forward.Waiting}
	if busy {
		out.PortNote = s.explainBusy(ctx, want, l.port)
		s.setNote(key, out.PortNote)
	}
	res, err := s.openLink(ctx, c, e, forwardURLVia(e, l.port, l.via), out, gate)
	res.Warning = joinWarning(res.Warning, l.warn)
	return res, err
}

// reuseForward opens the page of a forward another terminal runs. A pod chosen here cannot be applied to it: that forward
// is theirs, so the open is refused.
func (s *Session) reuseForward(ctx context.Context, c Connection, e entry.Entry, info lock.Info, gate Gate) (Opened, error) {
	if e.Pod != "" {
		return Opened{}, ErrPodElsewhere
	}
	out := Opened{Reused: true, ViaNote: reuseNote(e, info), Proxied: info.Via == entry.ViaProxy, Pod: info.Pod, Unused: info.State == lock.StateWaiting}
	return s.openLink(ctx, c, e, forwardURLVia(e, info.LocalPort, info.Via), out, gate)
}

// joinWarning puts a second warning after the first.
func joinWarning(a, b string) string {
	switch {
	case b == "":
		return a
	case a == "":
		return b
	}
	return a + "; " + b
}

// explainBusy says why the usual port was not used: what holds it, as far as deck can tell, and the port used instead.
func (s *Session) explainBusy(ctx context.Context, want, port int) string {
	who := s.holderOf(ctx, want)
	return fmt.Sprintf("the usual local port %d was busy, so port %d is used. Port %d is held by %s", want, port, want, who.Sentence())
}

func (s *Session) holderOf(ctx context.Context, port int) portholder.Holder {
	if s.PortHolder != nil {
		return s.PortHolder(ctx, port)
	}
	return portholder.Resolver{Locks: s.Locks, Self: os.Getpid()}.Who(ctx, port)
}

func (s *Session) setNote(key lock.Key, note string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st := s.running[key.Name()]; st != nil {
		st.note = note
	}
}

func forwardKey(identity string, e entry.Entry) lock.Key {
	return lock.Key{Cluster: identity, Namespace: e.Namespace, Target: e.Target, RemotePort: string(e.RemotePort), LocalPort: e.LocalPort}
}

func (s *Session) runningFor(key lock.Key) *started {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running[key.Name()]
}

// launch is what starting a forward gave: the port it listens on, the way it reaches the cluster, and what to tell the
// person.
type launch struct {
	port int
	// via is entry.ViaProxy for a page served through the service proxy, and empty for a port-forward.
	via string
	// warn says the record other terminals read could not be updated: the forward works, but they cannot see it.
	warn string
	// note says why the page is served through the proxy when the entry did not ask for it.
	note string
}

// specFor is the one place a forward.Spec is built from an entry: start, restart and the choice of a pod all use it,
// so a field the forwarder needs cannot be left out of one of them.
func specFor(e entry.Entry, port int) forward.Spec {
	return forward.Spec{
		Namespace: e.Namespace, Target: e.Target, RemotePort: e.RemotePort, LocalPort: port, Label: e.HostLabel(), Pod: e.Pod, Of: e.Of,
	}
}

// lazy says whether the forward of the entry starts on its first use.
func (s *Session) lazy(e entry.Entry) bool { return s.HonorStart && e.Start == entry.StartOnFirstUse }

// spec is what the forwarder is given for the entry on the port.
func (s *Session) spec(e entry.Entry, port int) forward.Spec {
	out := specFor(e, port)
	out.OnFirstUse = s.lazy(e)
	return out
}

// startSpec is the spec of a first start: a forward refused only at its first use is given what to fall back to.
func (s *Session) startSpec(c Connection, e entry.Entry, port int, via string) forward.Spec {
	spec := s.spec(e, port)
	if spec.OnFirstUse && via == "" && e.Via == "" && c.Proxy != nil {
		spec.Fallback = s.proxyFallback(c, e)
	}
	return spec
}

// startOne takes the lock, starts the forward with the forwarder and waits until it is up or lost.
func (s *Session) startOne(ctx context.Context, c Connection, e entry.Entry, key lock.Key, port int, fw forward.Forwarder, via string) (launch, error) {
	info := s.record(c, e)
	info.Via = via
	held, err := s.Locks.Acquire(key, info)
	if err != nil {
		return launch{}, err
	}
	h, err := fw.Start(context.WithoutCancel(ctx), s.startSpec(c, e, port, via))
	if err != nil {
		held.Release()
		return launch{}, err
	}
	up, err := awaitUpLooking(ctx, h, func(within context.Context) { s.lookAgain(within, c, e) })
	if err != nil {
		var notReady NoReadyPodError
		if errors.As(err, &notReady) && errors.Is(err, context.DeadlineExceeded) {
			// The wait's own time is spent, so the last read has a context of its own.
			notReady.Line = readinessLine(context.WithoutCancel(ctx), c, e)
			err = notReady
		}
		stopStarted(&started{handle: h, held: held})
		return launch{}, err
	}
	now := h.Status()
	info.LocalPort, info.Started, info.Pod, info.State, info.Reason = up, time.Now(), now.Pod, string(now.State), now.Reason
	info.Address = originOf(e, up, via)
	warn := ""
	if uerr := held.Update(info); uerr != nil {
		warn = "the forward is up, but its record could not be written, so other terminals cannot see it: " + uerr.Error()
	}
	s.mu.Lock()
	if s.running == nil {
		s.running = map[string]*started{}
	}
	st := &started{handle: h, held: held, cluster: key.Cluster, pod: e.Pod, record: &podRecord{held: held, info: info,
		origin: func(st forward.Status) string { return originOf(e, st.LocalPort, st.Via) }}}
	s.running[key.Name()] = st
	s.mu.Unlock()
	safego.Go(func() { s.pump(st) })
	s.watchStops()
	return launch{port: up, via: via, warn: warn}, nil
}

// stopStarted stops a forward this deck started and releases its lock.
func stopStarted(st *started) {
	if st == nil {
		return
	}
	for _, p := range st.logins {
		p.Close()
	}
	st.handle.Stop()
	st.held.Release()
}

// formerName is the name the entry had before it was renamed, or "".
func formerName(e entry.Entry) string {
	if e.Key == e.Name {
		return ""
	}
	return e.Key
}

// record is what the lock file says about the forward of the entry: whose it is, for the list of live forwards.
func (s *Session) record(c Connection, e entry.Entry) lock.Info {
	return lock.Info{
		RemotePort: string(e.RemotePort), Namespace: e.Namespace, Target: e.Target, Started: time.Now(), LocalPort: e.LocalPort,
		Entry: e.Name, Base: e.Base, Former: formerName(e), Context: c.Pin.Context, Terminal: s.Terminal, As: e.As,
	}
}

// awaitUp waits for the forward's state: up returns the port, lost returns its reason. Waiting for a
// Ready pod is the normal path and goes on until the safety timeout.
func awaitUp(ctx context.Context, h forward.Handle) (int, error) {
	return awaitUpLooking(ctx, h, nil)
}

// rechecker is a forward that says when it looked again for a ready pod and found none.
type rechecker interface{ Rechecks() <-chan struct{} }

// awaitUpLooking is awaitUp that calls look each time the forward saw the pods change while it waits.
func awaitUpLooking(ctx context.Context, h forward.Handle, look func(context.Context)) (int, error) {
	var rechecks <-chan struct{}
	if r, ok := h.(rechecker); ok && look != nil {
		rechecks = r.Rechecks()
	}
	ctx, cancel := context.WithTimeout(ctx, OpenTimeout)
	defer cancel()
	st := h.Status()
	if st.State == forward.Up || st.State == forward.Waiting {
		return st.LocalPort, nil
	}
	waiting := waitsForPod(st)
	for {
		select {
		case <-rechecks:
			look(ctx) // within the safety net of the wait
		case st := <-h.Updates():
			waiting = waitsForPod(st)
			if port, done, err := settled(st); done {
				return port, err
			}
		case <-ctx.Done():
			return 0, gaveUp(ctx.Err(), waiting)
		}
	}
}

// settled says whether a state ends the wait for a forward, with the port it is up on or why it will not come up.
func settled(st forward.Status) (port int, done bool, err error) {
	switch {
	case st.State == forward.Up, st.State == forward.Waiting:
		return st.LocalPort, true, nil
	case st.State == forward.Lost || st.Denied:
		// A refusal of the account does not clear by waiting: the session may try the service proxy.
		return 0, true, &deniedError{reason: st.Reason, denied: st.Denied}
	}
	return 0, false, nil
}

// gaveUp is the error of a wait whose context ended.
func gaveUp(cause error, waiting bool) error {
	err := fmt.Errorf("the forward did not come up: %w", cause)
	if waiting {
		return NoReadyPodError{err: err}
	}
	return err
}

// waitsForPod says the forward is waiting because its target has no Ready pod.
func waitsForPod(st forward.Status) bool {
	return st.State == forward.Reconnecting && st.Reason == forward.ReasonNoReadyPod
}

// NoReadyPodError is the error of a forward that did not come up while it waited for a Ready pod. When the wait ran out of
// time its text says so with the readiness line; else it is the cause's own.
type NoReadyPodError struct {
	err error
	// Line is the readiness line read when the wait ran out of time, or "".
	Line string
}

func (e NoReadyPodError) Error() string {
	switch {
	case e.err == nil:
		return "the forward did not come up"
	case !errors.Is(e.err, context.DeadlineExceeded):
		return e.err.Error()
	case e.Line == "":
		return noPodBecameReady
	}
	return noPodBecameReady + ": " + e.Line
}

// Unwrap gives the cause, so errors.Is still finds the deadline.
func (e NoReadyPodError) Unwrap() error { return e.err }

// openLink prepares the login, then opens the address. A login that fails does not stop the open.
func (s *Session) openLink(ctx context.Context, c Connection, e entry.Entry, link string, out Opened, gate Gate) (Opened, error) {
	out.URL = link
	header := s.chooseLogin(ctx, c, e, &out)
	if out.Unused && s.HonorStart {
		gate = leaveUnused // a look at the port would be its first use
	}
	if gate != nil {
		var open bool
		if link, open = applyGate(ctx, gate, link, &out); !open {
			out.dropNoLogin()
			return out, nil
		}
	}
	if header != nil {
		return s.openThroughLogin(ctx, c, e, link, out, header)
	}
	return s.showPage(ctx, e, link, out, gate == nil)
}

// showPage gives the browser the address and looks once at the page.
func (s *Session) showPage(ctx context.Context, e entry.Entry, link string, out Opened, ungated bool) (Opened, error) {
	out.URL = link
	if err := s.Browser.Open(ctx, link); err != nil {
		if !out.Held {
			return out, fmt.Errorf("opening the browser: %w", err)
		}
		// The forward deck started stays up, and the address is given with the error, as when a gate keeps the browser closed.
		out.URL, out.NotOpened, out.Address = "", true, link
		out.Warning = "the browser did not open: " + err.Error()
		out.dropNoLogin()
		return out, nil
	}
	s.afterOpen(ctx, e, link, &out, ungated)
	return out, nil
}

// leaveUnused keeps the browser closed and sends nothing to the address.
func leaveUnused(context.Context, string) Verdict { return Verdict{} }

// prepareLogin copies the credential, or reads it for a header login, and records what was done, or why nothing was.
func (s *Session) prepareLogin(ctx context.Context, c Connection, e entry.Entry, out *Opened) *auth.Header {
	res, err := c.Auth(e).Prepare(ctx, e)
	if err != nil {
		failed := "copied"
		if e.HeaderLogin() {
			failed = "sent"
		}
		out.Warning = "the credential was not " + failed + ": " + err.Error()
	}
	out.Hint = res.Hint
	if out.Hint == "" && err == nil && !e.HasCredential() {
		out.Hint = "no login is configured, so nothing was copied"
		out.NoLogin = true
		if cmd := entry.LoginCommand(e.LoginHint); cmd != "" {
			out.Hint += ". To sign in, run: " + cmd
		}
	}
	return res.Header
}

// applyGate shows the address to the gate and records its verdict in out. It returns the address to open and whether to
// open it.
func applyGate(ctx context.Context, gate Gate, link string, out *Opened) (string, bool) {
	v := gate(ctx, link)
	out.Probe = v.Report
	if v.Link != "" {
		link = v.Link
	}
	if !v.Open {
		out.URL, out.NotOpened, out.Address = "", true, link
		return link, false
	}
	out.URL = link
	return link, true
}

// forwardURL is the address of a forwarded entry on the loopback port: <slug>.localhost, so the forward has a cookie
// jar of its own, or plain localhost for an entry whose application pins its origin to it. The forward itself listens
// on the loopback addresses either way.
func forwardURL(e entry.Entry, port int) string { return forwardURLVia(e, port, e.Via) }

// forwardURLVia is forwardURL for a forward that reaches the cluster the named way: a page served through the service
// proxy is plain HTTP on the loopback port whatever the application's own scheme is.
func forwardURLVia(e entry.Entry, port int, via string) string {
	u := url.URL{Scheme: entry.SchemeVia(via, e.RemotePort), Host: loopback.ForwardHost(e.HostLabel(), port)}
	if e.Path != "" {
		u.Path = e.Path
	}
	return u.String()
}

// originOf is the address of a forward on the port without the entry's path.
func originOf(e entry.Entry, port int, via string) string {
	e.Path = ""
	return forwardURLVia(e, port, via)
}

// Address is the address the entry's forward answers on now, as this deck or the one that holds it knows it; empty while
// there is none.
func (s *Session) Address(e entry.Entry) string {
	if e.Kind != entry.KindForward {
		return ""
	}
	if st := s.runningFor(forwardKey(s.Current().Identity, e)); st != nil {
		now := st.handle.Status()
		if now.State != forward.Up || now.LocalPort == 0 {
			return ""
		}
		return forwardURLVia(e, now.LocalPort, now.Via)
	}
	// Built from this entry, not from the holder's record: the holder may know the forward by another name, and so
	// by another host name.
	info, ok := s.Holder(e)
	if !ok || info.LocalPort == 0 {
		return ""
	}
	return forwardURLVia(e, info.LocalPort, info.Via)
}

// Moved is where a forward another deck holds answers, after it changed its address.
type Moved struct{ Via, Address string }

// MovedElsewhere gives, by entry name, the forwards another deck holds that answer on another address than they were
// first said to.
func (s *Session) MovedElsewhere(entries []entry.Entry) map[string]Moved {
	out := map[string]Moved{}
	for _, e := range entries {
		if e.Kind != entry.KindForward || s.runningFor(forwardKey(s.Current().Identity, e)) != nil {
			continue
		}
		if info, ok := s.Holder(e); ok && info.Changed {
			out[e.Name] = Moved{Via: info.Via, Address: s.Address(e)}
		}
	}
	return out
}

// Status returns the state of the entry's forward in this deck, or the zero value.
func (s *Session) Status(e entry.Entry) forward.Status {
	if e.Kind != entry.KindForward {
		return forward.Status{}
	}
	if st := s.runningFor(forwardKey(s.Current().Identity, e)); st != nil {
		out := st.handle.Status()
		s.mu.Lock()
		out.Note = st.note
		s.mu.Unlock()
		return out
	}
	return forward.Status{}
}

// Close stops every forward this deck started and releases its locks.
func (s *Session) Close() {
	s.mu.Lock()
	all := s.running
	s.running = nil
	cancel, done := s.stopWatch, s.stopDone
	s.stopWatch = nil
	s.mu.Unlock()
	// A request being served ends first, so no record or request is left once Close returns.
	if cancel != nil {
		cancel()
		<-done
	}
	s.serving.Lock()
	defer s.serving.Unlock()
	for _, st := range all {
		stopStarted(st)
	}
}

// StopForward stops the forward this deck started for the entry and releases its lock; it does nothing when there is none.
func (s *Session) StopForward(e entry.Entry) {
	_ = s.StopForwardStem(forwardKey(s.Current().Identity, e).Name()) // none held here is not an error
}

// RunningForwards is how many forwards this session holds.
func (s *Session) RunningForwards() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.running)
}

// Hide hides or shows an entry, saved in the settings file.
func (s *Session) Hide(e entry.Entry, hide bool) error {
	return s.Store.Update(func(f *config.File) error {
		f.SetHidden(e, hide)
		return nil
	})
}

// Delete removes an entry of the settings file. A discovered entry is not in the file; hide it.
func (s *Session) Delete(e entry.Entry) error {
	return s.Store.Update(func(f *config.File) error { return f.DeleteEntry(e.Name) })
}

// Move moves an entry up (negative) or down inside its group and saves the order of the group.
func (s *Session) Move(entries []entry.Entry, name string, delta int) error {
	return s.Store.Update(func(f *config.File) error {
		f.MoveInGroup(entries, name, delta)
		return nil
	})
}

// MoveToGroup puts an entry in another group, last, and saves it.
func (s *Session) MoveToGroup(e entry.Entry, group string) error {
	return s.Store.Update(func(f *config.File) error {
		f.SetGroup(e, group)
		return nil
	})
}

// Changes delivers a signal when the state of any forward this deck runs changes; the text UI redraws on it.
func (s *Session) Changes() <-chan struct{} { return s.changeChan() }

// Notify signals the text UI that something it shows changed other than a forward, as a public route that answered does.
func (s *Session) Notify() {
	select {
	case s.changeChan() <- struct{}{}:
	default:
	}
}

func (s *Session) changeChan() chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.changes == nil {
		s.changes = make(chan struct{}, 1)
	}
	return s.changes
}

// pump turns the updates of a forward into change signals until the forward ends.
func (s *Session) pump(st *started) {
	h := st.handle
	ch := s.changeChan()
	for {
		select {
		case <-h.Updates():
		case <-h.Done():
			select {
			case ch <- struct{}{}:
			default:
			}
			return
		}
		st.record.follow(h.Status())
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// groupsOf lists the groups the entries have.
func groupsOf(es []entry.Entry) []string {
	var out []string
	for _, e := range es {
		if e.Group != "" {
			out = append(out, e.Group)
		}
	}
	return out
}

// The range of the local ports deck picks for an entry that names none: high enough to stay clear of the well-known
// services, and far from the ephemeral range.
const (
	portRangeStart = 20000
	portRangeSize  = 10000
)

// PreferredPort is the local port deck tries first for an entry with no localPort: a number in 20000 to 29999 derived
// from the cluster, namespace, target and remote port, so the same dashboard has the same address every day and the
// bookmark in the browser keeps working.
func PreferredPort(identity string, e entry.Entry) int {
	sum := sha256.Sum256([]byte(strings.Join([]string{identity, e.Namespace, e.Target, string(e.RemotePort)}, "\x00")))
	return portRangeStart + int(binary.BigEndian.Uint32(sum[:4])%portRangeSize)
}

// localPortFor is the port to start the forward on: the entry's own, else the preferred one when it is free, else 0 (any
// free port, which the forward chooses). busy says the preferred port was taken.
func (s *Session) portFree(port int) bool {
	if s.PortFree != nil {
		return s.PortFree(port)
	}
	return loopback.Available(port)
}

// startPort is localPortFor with a preferred port, taken when it is free and the entry sets none of its own.
func (s *Session) startPort(e entry.Entry, prefer int) (start, preferred int, busy bool) {
	start, preferred, busy = s.localPortFor(e)
	if prefer > 0 && e.LocalPort == 0 && s.portFree(prefer) {
		return prefer, preferred, false
	}
	return start, preferred, busy
}

func (s *Session) localPortFor(e entry.Entry) (start, preferred int, busy bool) {
	if e.LocalPort != 0 {
		return e.LocalPort, e.LocalPort, false
	}
	want := PreferredPort(s.Current().Identity, e)
	if s.portFree(want) {
		return want, want, false
	}
	return 0, want, true
}
