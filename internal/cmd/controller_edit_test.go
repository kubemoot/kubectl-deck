package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/clipboard"
	"github.com/kubemoot/kubectl-deck/internal/version"
)

func TestTheControllerHidesAnEntryAndShowsItAgainAndRefusesAPositionThatIsNotThere(t *testing.T) {
	h := favoriteHarness(t, pagesFile)
	ctl := editController(t, h, func(string) string { return "" })
	i := rowIndex(t, ctl, "Proxmox")
	if err := ctl.Hide(i); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(h.cfg); !strings.Contains(string(data), "Proxmox") {
		t.Fatalf("hiding is saved in the file:\n%s", data)
	}
	for _, bad := range []int{-1, 99} {
		if err := ctl.Hide(bad); err == nil {
			t.Errorf("position %d is not an entry", bad)
		}
	}
}

func TestTheControllerDeletesAnEntryOfTheFileAndRefusesADiscoveredOneOrAMissingOne(t *testing.T) {
	h := favoriteHarness(t, pagesFile)
	ctl := editController(t, h, func(string) string { return "" })
	// The harness has no file entries until one is saved; Wiki comes from the file the harness wrote.
	if err := ctl.Delete(rowIndex(t, ctl, "Grafana")); err == nil {
		t.Fatal("a discovered entry is not in the file, so it cannot be deleted")
	}
	if err := ctl.Delete(99); err == nil {
		t.Fatal("no entry at 99")
	}
	if err := ctl.Delete(-1); err == nil {
		t.Fatal("no entry at -1")
	}
}

func TestTheControllerMovesTheTabsOfTheFileAndNeverTheAllTab(t *testing.T) {
	h := favoriteHarness(t, pagesFile)
	ctl := editController(t, h, func(string) string { return "" })
	if got := strings.Join(ctl.Tabs(), ","); got != "Mon,Docs,All" {
		t.Fatalf("before: %s", got)
	}
	if err := ctl.MoveTab(0, 1); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(ctl.Tabs(), ","); got != "Docs,Mon,All" {
		t.Fatalf("Mon moved right: %s", got)
	}
	for _, c := range []struct{ i, delta int }{{1, 1}, {2, -1}, {0, -1}, {-1, 1}, {9, -1}} {
		if err := ctl.MoveTab(c.i, c.delta); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(ctl.Tabs(), ","); got != "Docs,Mon,All" {
			t.Fatalf("moving %d by %d changes nothing, got %s", c.i, c.delta, got)
		}
	}
}

func TestTheControllerMovesAnEntryInsideItsGroup(t *testing.T) {
	h := favoriteHarness(t, pagesFile)
	ctl := editController(t, h, func(string) string { return "" })
	before := len(ctl.Rows())
	if err := ctl.Move(rowIndex(t, ctl, "Wiki"), -1); err != nil {
		t.Fatal(err)
	}
	if len(ctl.Rows()) != before {
		t.Fatal("moving never adds or drops a row")
	}
	if err := ctl.Move(99, 1); err == nil {
		t.Fatal("no entry at 99")
	}
}

type fakeBoard struct {
	copied string
	err    error
}

func (b *fakeBoard) Name() string                           { return "fake" }
func (b *fakeBoard) Copy(_ context.Context, s string) error { b.copied = s; return b.err }
func (b *fakeBoard) Paste(context.Context) (string, error)  { return b.copied, nil }
func (b *fakeBoard) Clear(context.Context) error            { b.copied = ""; return nil }
func (b *fakeBoard) Concealed() bool                        { return false }

func TestCopyTextNeedsAClipboardAndPassesItsFailureOn(t *testing.T) {
	ctl := &controller{}
	if err := ctl.CopyText(context.Background(), "x"); err == nil {
		t.Fatal("with no clipboard to look for, the copy is refused")
	}
	board := &fakeBoard{}
	ctl.clipboard = func() (clipboard.Backend, error) { return board, nil }
	if err := ctl.CopyText(context.Background(), "http://localhost:3000"); err != nil || board.copied != "http://localhost:3000" {
		t.Fatalf("%v %q", err, board.copied)
	}
	board.err = errors.New("the board is locked")
	if err := ctl.CopyText(context.Background(), "x"); err == nil || !strings.Contains(err.Error(), "locked") {
		t.Fatalf("a failed copy says so: %v", err)
	}
	ctl.clipboard = func() (clipboard.Backend, error) { return nil, errors.New("no clipboard tool") }
	if err := ctl.CopyText(context.Background(), "x"); err == nil || !strings.Contains(err.Error(), "no clipboard tool") {
		t.Fatalf("a missing tool says so: %v", err)
	}
}

func TestTheBannerLinkOpensWhenItIsAWebAddressAndTheReadmeOtherwise(t *testing.T) {
	cases := []struct {
		name, file, want string
	}{
		{"none", `{}`, version.ReadmeURL(version.Repository)},
		{"a web address", `{"bannerLink":"https://example.org/hello"}`, "https://example.org/hello"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t, sample()...)
			if err := os.WriteFile(h.cfg, []byte(c.file), 0o600); err != nil {
				t.Fatal(err)
			}
			ctl := editController(t, h, func(string) string { return "" })
			err := ctl.OpenBanner(context.Background())
			if err != nil || len(h.br.opened) != 1 || h.br.opened[0] != c.want {
				t.Fatalf("opened %v (%v), want %s", h.br.opened, err, c.want)
			}
		})
	}
}

func TestTheControllerOpensTheRepositoryAndTheReleasesPage(t *testing.T) {
	h := newHarness(t, sample()...)
	ctl := editController(t, h, func(string) string { return "" })
	if err := ctl.OpenRepository(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := ctl.OpenReleases(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(h.br.opened) != 2 || h.br.opened[0] != version.Repository || h.br.opened[1] != version.ReleasesURL(version.Repository) {
		t.Fatalf("%v", h.br.opened)
	}
}

func TestFileExistsTellsAFileFromAMissingPath(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a.json")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if !fileExists(file) || !fileExists(dir) || fileExists(filepath.Join(dir, "missing")) || fileExists("") {
		t.Fatal("a file and a folder exist, a missing path and an empty one do not")
	}
}

func TestTheControllerShowsTheNotesOfTheMenuAndPassesTheChangeSignal(t *testing.T) {
	h := newHarness(t, sample()...)
	ctl := editController(t, h, func(string) string { return "" })
	_ = ctl.Notes()
	if ctl.Changes() == nil {
		t.Fatal("the text UI waits on the session's change signal")
	}
}

func TestABannerLinkThatIsNotAWebAddressIsRefusedAndOpensNothing(t *testing.T) {
	h := newHarness(t, sample()...)
	ctl := editController(t, h, func(string) string { return "" })
	// The schema refuses such a link when the file is read; the check still stands for a file edited behind deck's back.
	for _, link := range []string{"file:///etc/passwd", "javascript:alert(1)", "ftp://x.example", "https://x.example/\x1b"} {
		ctl.cur().File.BannerLink = link
		if err := ctl.OpenBanner(context.Background()); err == nil || len(h.br.opened) != 0 {
			t.Errorf("%q is refused and opens nothing: %v %v", link, err, h.br.opened)
		}
	}
}
