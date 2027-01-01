// Package cmd is the command line: the kubectl deck text UI and its subcommands. It builds the
// session from the real cluster, settings file and platform, and everything it prints goes through
// the sanitizing writer.
package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/spf13/pflag"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/metadata"
	"k8s.io/client-go/rest"

	"github.com/kubemoot/kubectl-deck/internal/auth"
	"github.com/kubemoot/kubectl-deck/internal/browser"
	"github.com/kubemoot/kubectl-deck/internal/clipboard"
	"github.com/kubemoot/kubectl-deck/internal/cluster"
	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/credential"
	"github.com/kubemoot/kubectl-deck/internal/discovery"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/execx"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/pagecheck"
	"github.com/kubemoot/kubectl-deck/internal/platform"
	"github.com/kubemoot/kubectl-deck/internal/portcheck"
	"github.com/kubemoot/kubectl-deck/internal/portholder"
	"github.com/kubemoot/kubectl-deck/internal/proxy"
	"github.com/kubemoot/kubectl-deck/internal/routes"
	"github.com/kubemoot/kubectl-deck/internal/session"
	"github.com/kubemoot/kubectl-deck/internal/shared"
	"github.com/kubemoot/kubectl-deck/internal/stopper"
)

// app holds what the commands share.
type app struct {
	flags        *cluster.Flags
	settingsFlag string
	insecure     bool
	noBanner     bool
	noColor      bool
	noMouse      bool
	noMotion     bool
	noBrowser    bool
	// skinFlag is --skin.
	skinFlag string
	// sensor tells forwards that the machine woke or its network changed; one serves every cluster of the run.
	sensor forward.Sensor
	// streams are the command line's own streams, unwrapped: what a command run beside the forwards is attached to.
	streams Streams
	// fromTerminal says a terminal gives that command its Ctrl+C itself; nil asks the system, and tests replace it.
	fromTerminal func(pid int) bool
	// copied remembers the credential deck last put on the clipboard, to clear it on a switch of context.
	copied copyTracker
	// need says how much of the command needs the cluster, so whether its server is asked before anything else is.
	need clusterNeed
	// down says why the cluster could not be reached, for a command that goes on without it; nil otherwise.
	down error
	// progress is where the connecting state shows before there is a menu: standard error when it is a terminal, else
	// nil.
	progress io.Writer
	// terminal says whether standard input and output are both terminals; tests replace it.
	terminal func() bool
	page     string
	favorite bool
	// resPort and resPath are --port and --path of the kind/name form of open.
	resPort string
	resPath string
	// pod and pick are --pod and --pick of open: the pod to forward to, or ask for it.
	pod  string
	pick bool
	// via is --via of open: forward or proxy, or empty for the entry's own way.
	via string
	// login is --login of open: clipboard or header, or empty for the entry's own way.
	login  string
	getenv func(string) string
	// newSession builds the session; tests replace it.
	newSession func(ctx context.Context, errOut io.Writer) (*session.Session, error)
	// liveSession gives the session that reads the lock records for list --forwards; tests replace it.
	liveSession func() *session.Session
	// newStopper builds what stops the forwards of other decks. Tests replace it.
	newStopper func(locks lock.Store) stopper.Stopper
	// newAsker builds what asks another deck to stop one forward. Tests replace it.
	newAsker func(locks lock.Store) stopper.Stopper
	// checkWait is how long validate waits for the cluster; tests shorten it.
	checkWait time.Duration
	// terminated says whether a termination signal ended the run.
	terminated func() bool
	// runEditor runs the editor on a file; tests replace it.
	runEditor func(ctx context.Context, argv []string, out, errOut io.Writer) error
	// detectClipboard finds the clipboard; tests replace it.
	detectClipboard func() (clipboard.Backend, error)
	// appAnswers asks once whether the app behind a forward answers, for up; tests replace it.
	appAnswers func(ctx context.Context, address string) (int, error)
	// inspect looks at a forwarded port before the browser opens it; tests replace it.
	inspect func(ctx context.Context, address, declared string) portcheck.Report
	// routeBook builds the book of public routes of a cluster; tests replace it.
	routeBook func(pin *cluster.Pinned) *routes.Book
	// publicInspect looks at the address of a public route; the zero value is the real look, and tests give it a connection.
	publicInspect portcheck.Inspector
	// shared reads the files the settings share; sharedLoader builds it.
	shared *shared.Loader
	// menu is set for a command run from the menu's prompt.
	menu *menuHold
	// forward is --forward of open: the forward even when a public route answers.
	forward bool
	// openTUI runs the text UI; tests replace it.
	openTUI func(ctx context.Context, s *session.Session, m *session.Menu, ui uiConfig) error
}

func newApp() *app {
	a := &app{flags: cluster.NewFlags(), getenv: os.Getenv}
	a.newSession = a.realSession
	if isTerminal(os.Stderr) {
		a.progress = os.Stderr
	}
	a.newStopper = stopper.New
	a.newAsker = asker
	a.checkWait = checkWait
	a.runEditor = func(ctx context.Context, argv []string, out, errOut io.Writer) error {
		return execx.Foreground(ctx, argv, os.Stdin, out, errOut)
	}
	a.inspect = portcheck.Inspector{}.Inspect
	a.appAnswers = pagecheck.Checker{}.Ready
	a.routeBook = realRouteBook
	a.openTUI = runTUI
	a.terminal = func() bool { return isTerminal(os.Stdin) && isTerminal(os.Stdout) }
	a.detectClipboard = func() (clipboard.Backend, error) { return clipboard.Detect(clipboard.OSEnv()) }
	return a
}

// addFlags registers the flags every command shares: the three kubectl flags deck honors and --settings.
func (a *app) addFlags(fs *pflag.FlagSet) {
	fs.StringVar(a.flags.KubeConfig, "kubeconfig", "", "path to the kubeconfig file (default: KUBECONFIG or ~/.kube/config)")
	fs.StringVar(a.flags.Context, "context", "", "the kubeconfig context to use; deck resolves it once at start and keeps it")
	fs.StringVarP(a.flags.Namespace, "namespace", "n", "", "the namespace to read when your account is not allowed to list all namespaces (deck then looks only here)")
	fs.BoolVar(&a.insecure, "insecure-settings", false, "load a settings file that other users can write or that another user owns (deck runs the commands it lists)")
	fs.BoolVar(&a.noBanner, "no-banner", false, "do not show the deck banner at the top of the text UI")
	fs.BoolVar(&a.noColor, "no-color", false, "do not use color in the text UI (also off with NO_COLOR, TERM=dumb, or when output is not a terminal)")
	fs.StringVar(&a.skinFlag, "skin", "", "the colors of the text UI for this run: deck, k9s (what no setting means), or a skin name or path")
	fs.BoolVar(&a.noBrowser, "no-browser", false, "do not start a browser: print the address to open")
	fs.BoolVar(&a.noMouse, "no-mouse", false, "do not use the mouse in the text UI")
	fs.BoolVar(&a.noMotion, "no-motion", false, "do not animate the text UI: a starting forward shows a still dot (also REDUCE_MOTION=1, NO_COLOR and TERM=dumb)")
	fs.StringVar(&a.settingsFlag, "settings", "", "path to the deck settings file (default: "+config.EnvSettings+", or settings.json in the XDG config folder)")
}

func (a *app) store(warn io.Writer) (config.Store, error) {
	path, err := config.Path(a.settingsFlag, a.getenv)
	if err != nil {
		return config.Store{}, err
	}
	state, err := config.StateDir(a.getenv)
	if err != nil {
		return config.Store{}, err
	}
	return config.Store{Path: path, Warn: warn, Insecure: a.insecure, StateDir: state, Shared: a.sharedLoader()}, nil
}

// sharedLoader is the run's one reader of shared files, so an address is fetched once in a run.
func (a *app) sharedLoader() *shared.Loader {
	if a.shared == nil {
		a.shared = &shared.Loader{}
		if dir, err := config.CacheDir(a.getenv); err == nil {
			a.shared.Cache = config.SharedCache{Dir: dir}
		}
	}
	return a.shared
}

// realSession connects to the cluster and wires every part to its real implementation.
func (a *app) realSession(ctx context.Context, errOut io.Writer) (*session.Session, error) {
	store, err := a.store(errOut)
	if err != nil {
		return nil, err
	}
	pin, err := cluster.Pin(ctx, a.flags, a.startChecks(store)...)
	if err != nil {
		return nil, err
	}
	conn, err := a.connection(pin, store)
	if err != nil {
		return nil, err
	}
	if a.down != nil {
		withoutCluster(conn, a.down)
	}
	s := &session.Session{
		Pin: pin, Store: store, Forwarder: conn.Forwarder, Proxy: conn.Proxy, Discover: conn.Discover, Auth: conn.Auth,
		Locks:     lock.Store{Dir: lock.DefaultDir(a.getenv)},
		Browser:   a.opener(store, errOut),
		Pages:     pagecheck.Checker{},
		ClearCopy: a.copied.clear,
		// With no browser nothing opens a forward deck starts, so start on-first-use can wait for the person.
		HonorStart: a.noBrowser,
		Terminal:   platform.CurrentTerminal(),
		PortHolder: func(ctx context.Context, port int) portholder.Holder {
			return portholder.Resolver{
				Locks: lock.Store{Dir: lock.DefaultDir(a.getenv)}, OS: portholder.OS(execx.OS{}), Self: os.Getpid(), WSL: platform.Current().IsWSL(),
			}.Who(ctx, port)
		},
		Connect: func(ctx context.Context, name string) (*session.Connection, error) {
			return a.connectTo(ctx, store, name)
		},
	}
	if *a.flags.Namespace != "" {
		s.Namespaces = []string{*a.flags.Namespace}
	}
	return s, nil
}

// connection wires the parts that belong to one pinned cluster: discovery, the forwarder and the authenticators.
func (a *app) connection(pin *cluster.Pinned, store config.Store) (*session.Connection, error) {
	dyn, err := dynamic.NewForConfig(pin.Config)
	if err != nil {
		return nil, err
	}
	meta, err := metadata.NewForConfig(pin.Config)
	if err != nil {
		return nil, err
	}
	d := discovery.Discoverer{Meta: meta, Dynamic: dyn, Client: pin.Client, Cluster: pin.Identity, Context: pin.Context}
	return &session.Connection{
		Pin:       pin,
		Forwarder: &forward.Client{Kubernetes: pin.Client, Backend: forward.SPDY{Config: pin.Config, Client: pin.Client}, Events: &a.sensor},
		Proxy:     &proxy.Client{Kubernetes: pin.Client, Config: pin.Config},
		Discover: func(ctx context.Context, req discovery.Request) discovery.Result {
			run := d
			run.Catalog = req.Catalog
			return run.Discover(ctx, req.Namespaces)
		},
		Auth: a.authFor(pin, store),
	}, nil
}

// connectTo connects to another context of the same kubeconfig for a switch. Only the kubeconfig carries over: the
// namespace and the other connection flags of the command line belong to the context deck started in. A context whose
// API server does not answer is refused in words, before anything changes. deck reads the kubeconfig and never writes it.
func (a *app) connectTo(ctx context.Context, store config.Store, name string) (*session.Connection, error) {
	flags := cluster.NewFlags()
	flags.KubeConfig = a.flags.KubeConfig
	flags.Context = &name
	pin, err := cluster.Pin(ctx, flags, reachable)
	if err != nil {
		return nil, fmt.Errorf("cannot switch to %s: %w", name, err)
	}
	return a.connection(pin, store)
}

// reachable refuses a context whose API server does not answer, and names the server.
func reachable(ctx context.Context, cfg *rest.Config, server string) error {
	client, err := cluster.NewClient(cfg)
	if err != nil {
		return err
	}
	if err := cluster.Reach(ctx, client); err != nil {
		return &serverError{server: server, err: err}
	}
	return nil
}

// authFor builds the per-entry authenticator. The clipboard is found only when an entry needs it.
func (a *app) authFor(pin *cluster.Pinned, store config.Store) func(entry.Entry) auth.Authenticator {
	keep := config.DefaultClipboardClear
	if f, err := store.Load(); err == nil {
		keep = f.ClipboardClear()
	}
	var once sync.Once
	var board clipboard.Backend
	var boardErr error
	backend := func() (clipboard.Backend, error) {
		once.Do(func() { board, boardErr = a.detectClipboard() })
		return board, boardErr
	}
	cb := auth.Clipboard{
		Resolver: credential.Resolver{Client: pin.Client, Runner: execx.OS{}, Getenv: a.getenv},
		Backend:  backend, ClearAfter: keep, Spawn: spawnClear, Copied: a.copied.note,
		Off: func() bool { return a.clipboardOff(store) },
	}
	return func(e entry.Entry) auth.Authenticator { return auth.For(e, cb) }
}

// clipboardOff says whether no login may be copied now: by the environment variable, else by the settings file. A file
// that cannot be read counts as off, so a broken file never turns the opt-out off.
func (a *app) clipboardOff(store config.Store) bool {
	if off, set := config.NoClipboardSet(a.getenv); set {
		return off
	}
	store.Warn, store.Shared = nil, nil // no shared file can set it, and the warning was given when the menu loaded
	f, err := store.Load()
	return err != nil || f.ClipboardOff(a.getenv)
}

// spawnClear starts the detached helper: this binary's hidden clipboard-clear command. The fingerprint
// goes in on standard input, not in the argument list.
func spawnClear(ctx context.Context, after time.Duration, sha string) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("finding the deck binary: %w", err)
	}
	argv := []string{exe, clearCommand, "--after", after.String(), "--" + shaFlag, stdinMarker}
	return execx.StartDetached(ctx, argv, sha+"\n")
}

// opener is the browser of a session: the real one, or with --no-browser one that prints the address as a link.
func (a *app) opener(_ config.Store, out io.Writer) session.Opener {
	if !a.noBrowser {
		return browser.Opener{Env: platform.Current()}
	}
	return &printOpener{out: out, links: a.linksOn()}
}

// linksOn reports whether standard error takes terminal hyperlinks: a terminal, with color, not NO_COLOR, not TERM=dumb.
func (a *app) linksOn() bool {
	return isTerminal(os.Stderr) && !a.noColor && a.getenv("NO_COLOR") == "" && a.getenv("TERM") != "dumb"
}
