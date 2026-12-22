package tui

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/menu"
)

const emptyCtx = "docker-desktop"

func emptyModel(rows []menu.Row, notes []string, tabs []string, onPage func(int, menu.Row) bool) Model {
	c := &fakeCtl{rows: rows, notes: notes, noNotes: notes == nil, tabs: tabs, onPage: onPage, changes: make(chan struct{}, 1),
		hdr: &Header{Context: emptyCtx, Cluster: "https://k.example"}}
	return sized(New(context.Background(), c), 100, 24)
}

func hiddenNamed(names ...string) []menu.Row {
	var rows []menu.Row
	for _, n := range names {
		rows = append(rows, menu.Row{Name: n, Kind: "forward", Hidden: true, Openable: true})
	}
	return rows
}

var emptyCases = []struct {
	name  string
	model func() Model
	want  []string
}{
	{"empty_nothing_found", func() Model { return emptyModel(nil, nil, nil, nil) },
		[]string{"No dashboards found on docker-desktop. Add an entry in settings (s), or install an app from the catalog list in the README."}},
	{"empty_unauthorized", func() Model {
		return emptyModel(nil, []string{"the cluster refused your credentials (Unauthorized), so discovery found nothing. kubectl fails the same way; renew this context's credentials"}, nil, nil)
	}, []string{"Nothing to show on docker-desktop.", "- The cluster refused your credentials (Unauthorized), so discovery found nothing."}},
	{"empty_one_hidden", func() Model { return emptyModel(hiddenNamed("Headlamp"), nil, nil, nil) },
		[]string{"Nothing to show on docker-desktop.", "- Headlamp is hidden; press a to show hidden entries."}},
	{"empty_three_hidden", func() Model { return emptyModel(hiddenNamed("A", "B", "C"), nil, nil, nil) },
		[]string{"- A, B and C are hidden; press a to show hidden entries."}},
	{"empty_four_hidden", func() Model { return emptyModel(hiddenNamed("A", "B", "C", "D"), nil, nil, nil) },
		[]string{"- 4 entries are hidden; press a to show hidden entries."}},
	{"empty_page_in_this_context", func() Model {
		rows := []menu.Row{{Name: "Grafana", Kind: "forward", Openable: true}}
		return emptyModel(rows, nil, []string{"All", "Ops"}, func(page int, _ menu.Row) bool { return page == 0 })
	}, nil},
}

func TestEveryEmptyCaseSaysWhyInTheListAndNeverPointsAtNotesAbove(t *testing.T) {
	for _, c := range emptyCases {
		t.Run(c.name, func(t *testing.T) {
			out := viewText(c.model())
			if m := regexp.MustCompile(`(?i)\babove\b`).FindString(out); m != "" || strings.Contains(out, "notes") {
				t.Fatalf("the text points at something the person cannot see:\n%s", out)
			}
			flat := strings.Join(strings.Fields(strings.ReplaceAll(out, "│", " ")), " ")
			for _, want := range c.want {
				if !strings.Contains(flat, want) {
					t.Errorf("lacks %q:\n%s", want, out)
				}
			}
			golden(t, c.name+".txt", out)
		})
	}
}

func TestAPageEmptyOnlyInThisContextSaysSoOnThatPage(t *testing.T) {
	m := emptyCases[5].model()
	next, _ := m.Update(key("tab"))
	out := viewText(next.(Model))
	if !strings.Contains(out, "Nothing on this page in docker-desktop.") {
		t.Fatalf("%s", out)
	}
}

func TestPressingAShowsTheHiddenEntryThatTheEmptyStateNamed(t *testing.T) {
	m := emptyCases[2].model()
	next, _ := m.Update(key("a"))
	if out := viewText(next.(Model)); strings.Contains(out, "Nothing to show") || !strings.Contains(out, "Headlamp") {
		t.Fatalf("%s", out)
	}
}

// golden compares text with testdata/<name>; DECK_UPDATE_GOLDEN=1 rewrites the file.
func golden(t *testing.T, name, got string) {
	t.Helper()
	lines := strings.Split(got, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	got = strings.Join(lines, "\n") + "\n"
	path := filepath.Join("testdata", name)
	if os.Getenv("DECK_UPDATE_GOLDEN") != "" {
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != got {
		t.Errorf("%s:\n%s\nwant:\n%s", name, got, want)
	}
}
