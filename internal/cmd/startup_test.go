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
func assertEndsAtOnce(t *testing.T, args []string, address string, reasons ...string) {
	t.Helper()
	a, settings := downApp(t)
	shown, err := runDown(t, a, settings, address, args)
	if err == nil || exitStatus(err) != 1 || !slices.Contains(reasonLines(downContext+": cannot reach "+address, reasons), err.Error()) {
		t.Fatalf("got %v, want one of the reasons %q with status 1", err, reasons)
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

// droppedReasons are the ways a server that hangs up shows to the client: the end of the stream, or a reset when the close
// arrives while the request is unread. Which one depends on timing; both are the same refusal.
var droppedReasons = []string{"the connection was closed", "connection reset"}

// reasonLines is the line for each reason, after its lead.
func reasonLines(lead string, reasons []string) []string {
	out := make([]string, len(reasons))
	for i, r := range reasons {
		out[i] = lead + ": " + r
	}
	return out
}

func TestACommandThatNeedsTheClusterAsksADroppingServerOnce(t *testing.T) {
	for name, args := range clusterCommands() {
		t.Run(name, func(t *testing.T) {
			address, seen := hangUp(t)
			assertEndsAtOnce(t, args, address, droppedReasons...)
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
		assertDownMenu(ctx, t, &controller{s: s, m: m}, downContext+": cannot reach "+address, droppedReasons...)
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

// downReason fails unless the notes are the server and one of the reasons, and returns that reason.
func downReason(t *testing.T, notes []string, server string, reasons []string) string {
	t.Helper()
	if len(notes) != 2 || notes[0] != server || !slices.Contains(reasonLines("reason", reasons), notes[1]) {
		t.Fatalf("notes %q, want %q and one of the reasons %q", notes, server, reasons)
	}
	return strings.TrimPrefix(notes[1], "reason: ")
}

// assertDownMenu fails unless the menu has the settings entries and the warning, and a forward fails with it.
func assertDownMenu(ctx context.Context, t *testing.T, c *controller, server string, reasons ...string) {
	t.Helper()
	warning := server + ": " + downReason(t, c.Notes(), server, reasons)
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
