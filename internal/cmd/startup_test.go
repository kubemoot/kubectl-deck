package cmd

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/session"
)

// clusterCommands are the command lines that cannot work without the cluster.
func clusterCommands() map[string][]string {
	return map[string][]string{
		"up":       {"up", forwardName, "--context", downContext},
		"status":   {"status", forwardName},
		"routes":   {"routes", forwardName},
		"open":     {"open", forwardName},
		"annotate": {"annotate", "svc/grafana"},
		"unlisted": {"open", "svc/grafana"},
	}
}

// attempts is how often the command may ask: the check alone, and for a command that goes on without the cluster also
// the identity and, for a name the settings file lacks, the one read of it.
func attempts(command string) int32 {
	switch command {
	case "open":
		return 2
	case "unlisted":
		return 3
	}
	return 1
}

// The entries of the settings file of these tests: a link, which needs no cluster, and a forward, which does.
const (
	linkName        = "Wiki"
	forwardName     = "Grafana"
	downSettingsDoc = `{"entries":[{"name":"Wiki","kind":"url","url":"https://wiki.example"},` +
		`{"name":"Grafana","kind":"forward","namespace":"mon","target":"svc/grafana","remotePort":"80"}]}`
)

// downApp is an app whose current context is the server at the address, with the settings file of these tests.
func downApp(t *testing.T) (*app, string) {
	t.Helper()
	settings := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(settings, []byte(downSettingsDoc), 0o600); err != nil {
		t.Fatal(err)
	}
	a := realApp(t, "", "")
	a.terminal = func() bool { return true }
	return a, settings
}

// runDown runs the command line of the app against the server as the context "down".
func runDown(t *testing.T, a *app, settings, address string, args []string) (string, error) {
	t.Helper()
	kubeconfig := kubeconfigFor(t, downContext, map[string]string{downContext: address})
	out, errOut, progress := &bytes.Buffer{}, &bytes.Buffer{}, &bytes.Buffer{}
	a.progress = progress
	root := newRoot(a, Streams{In: strings.NewReader(""), Out: out, Err: errOut})
	root.SetArgs(append(args, "--kubeconfig", kubeconfig, "--settings", settings, "--no-browser"))
	err := root.ExecuteContext(context.Background())
	return progress.String() + out.String() + errOut.String(), err
}

// assertEndsAtOnce fails unless the command ends with the server, the reason and the status of a failure.
func assertEndsAtOnce(t *testing.T, args []string, address, reason string) {
	t.Helper()
	a, settings := downApp(t)
	shown, err := runDown(t, a, settings, address, args)
	want := downContext + ": cannot reach " + address + ": " + reason
	if err == nil || err.Error() != want || exitStatus(err) != 1 {
		t.Fatalf("got %v, want %q with status 1", err, want)
	}
	if !strings.Contains(shown, "connecting to down (Ctrl+C cancels)") || !strings.HasSuffix(shown, " \r") {
		t.Fatalf("the connecting state shows and is erased: %q", shown)
	}
}

func TestACommandThatNeedsTheClusterEndsAtOnceWhenItRefuses(t *testing.T) {
	for name, args := range clusterCommands() {
		t.Run(name, func(t *testing.T) { assertEndsAtOnce(t, args, refusedAddress(), "connection refused") })
	}
}

func TestACommandThatNeedsTheClusterAsksADroppingServerOnce(t *testing.T) {
	for name, args := range clusterCommands() {
		t.Run(name, func(t *testing.T) {
			address, seen := hangUp(t)
			assertEndsAtOnce(t, args, address, "the connection was closed")
			if n := seen.Load(); n > attempts(name) {
				t.Fatalf("asked %d times", n)
			}
		})
	}
}

func TestListStillShowsTheSettingsWhenTheClusterIsDown(t *testing.T) {
	address := refusedAddress()
	a, settings := downApp(t)
	shown, err := runDown(t, a, settings, address, []string{"list"})
	if err != nil || !strings.Contains(shown, linkName) || strings.Contains(shown, "connecting") {
		t.Fatalf("list does not need the cluster: %v %q", err, shown)
	}
}

func TestACancelledOrAnsweredCheckIsNotAnUnreachableCluster(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	answered := &serverError{server: "https://k.example", err: errors.New("Unauthorized")}
	if err := atStart(ctx, "lab", answered); err != nil {
		t.Fatalf("a server that answered is read as before: %v", err)
	}
	cancel()
	if err := atStart(ctx, "lab", answered); !errors.Is(err, context.Canceled) {
		t.Fatalf("%v", err)
	}
}

func TestOpenOfALinkWorksWhileTheClusterIsDown(t *testing.T) {
	address, _ := hangUp(t)
	a, settings := downApp(t)
	shown, err := runDown(t, a, settings, address, []string{"open", linkName})
	if err != nil || !strings.Contains(shown, "wiki.example") {
		t.Fatalf("%v %q", err, shown)
	}
}

func TestTheMenuStartsWithTheLinksAndTheWarningWhileTheClusterIsDown(t *testing.T) {
	address, seen := hangUp(t)
	a, settings := downApp(t)
	ran := false
	a.openTUI = func(ctx context.Context, s *session.Session, m *session.Menu, _ uiConfig) error {
		ran = true
		assertDownMenu(ctx, t, &controller{s: s, m: m}, downContext+": cannot reach "+address, "the connection was closed")
		return nil
	}
	if _, err := runDown(t, a, settings, address, nil); err != nil || !ran {
		t.Fatalf("the menu starts: %v", err)
	}
	// The check, the identity, and the forward's read of its pods and check: one attempt each, and the version the
	// header asks for in the background.
	if n := seen.Load(); n > 5 {
		t.Fatalf("asked %d times: a call was tried again", n)
	}
}

// assertDownMenu fails unless the menu has the settings entries and the warning, and a forward fails with it.
func assertDownMenu(ctx context.Context, t *testing.T, c *controller, server, reason string) {
	t.Helper()
	want := []string{server, "reason: " + reason}
	if notes := c.Notes(); !slices.Equal(notes, want) {
		t.Fatalf("notes %q, want %q", notes, want)
	}
	warning := server + ": " + reason
	rows := c.Rows()
	if len(rows) != 2 {
		t.Fatalf("%+v", rows)
	}
	for i, r := range rows {
		_, err := c.Open(ctx, i)
		if r.Name == linkName && err != nil {
			t.Fatalf("the link opens: %v", err)
		}
		if r.Name == forwardName && (err == nil || !strings.Contains(err.Error(), warning)) {
			t.Fatalf("the forward fails with the reason: %v", err)
		}
	}
}
