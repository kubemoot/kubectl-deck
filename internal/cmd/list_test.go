package cmd

import (
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

// tableEntries are three entries of mixed widths, one with an East Asian name (two columns a character) and a long
// target that must widen its column and not be cut.
func tableEntries() []entry.Entry {
	return []entry.Entry{
		{Name: "Grafana", Kind: entry.KindForward, Namespace: "mon", Target: "svc/grafana", RemotePort: "http", Source: entry.SourceService, Cluster: fakeIdentity, Group: "Monitoring"},
		{Name: "日本語", Kind: entry.KindURL, URL: "https://example.org/a/very/long/address/that/is/never/cut/short", Source: entry.SourceFile, Group: "Docs"},
		{Name: "Argo CD", Kind: entry.KindURL, URL: "https://argo.example", Source: entry.SourceCatalog},
	}
}

func listOut(t *testing.T, args ...string) (string, string) {
	t.Helper()
	h := newHarness(t, tableEntries()...)
	if err := h.run(t, append([]string{"list"}, args...)...); err != nil {
		t.Fatal(err)
	}
	return h.out.String(), h.errOut.String()
}

func TestListDefaultIsAnAlignedTable(t *testing.T) {
	out, _ := listOut(t)
	want := "NAME      GROUP        KIND      TARGET\n" +
		"\u65e5\u672c\u8a9e    Docs         url       https://example.org/a/very/long/address/that/is/never/cut/short\n" +
		"Grafana   Monitoring   forward   mon/svc/grafana :http\n" +
		"Argo CD   Other        url       https://argo.example\n"
	if out != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestListWideAddsPageStateLocalSourceAndLogin(t *testing.T) {
	out, _ := listOut(t, "-o", "wide")
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if got := strings.Fields(lines[0]); strings.Join(got, " ") != "NAME GROUP KIND TARGET PAGE STATE LOCAL SOURCE LOGIN SHOW IN" {
		t.Fatalf("headers: %q", lines[0])
	}
	for _, want := range []string{"idle", "annotation"} {
		if !strings.Contains(lines[2], want) {
			t.Errorf("Grafana's row lacks %q: %q", want, lines[2])
		}
	}
	if strings.ContainsAny(out, "\u25cf\u25cb\u25cd\u25cc") {
		t.Errorf("a pipe gets no glyph: %q", out)
	}
	if !strings.Contains(lines[3], "catalog") || !strings.Contains(lines[1], "settings") {
		t.Errorf("sources: %q %q", lines[3], lines[1])
	}
}

func TestListNameIsOneNamePerLine(t *testing.T) {
	out, _ := listOut(t, "-o", "name")
	if want := "日本語\nGrafana\nArgo CD\n"; out != want {
		t.Fatalf("got %q want %q", out, want)
	}
}

func TestListNoHeadersDropsTheFirstLine(t *testing.T) {
	out, _ := listOut(t, "--no-headers")
	if strings.Contains(out, "NAME") || !strings.HasPrefix(out, "日本語") {
		t.Fatalf("%q", out)
	}
}

func TestListContextLineGoesToStderrEvenWhenPiped(t *testing.T) {
	out, errOut := listOut(t)
	if !strings.Contains(errOut, "context prod") || strings.Contains(out, "context ") {
		t.Fatalf("stdout %q, stderr %q", out, errOut)
	}
}

func TestEveryColumnLinesUpByDisplayWidth(t *testing.T) {
	for _, args := range [][]string{nil, {"-o", "wide"}} {
		out, _ := listOut(t, args...)
		lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
		header := lines[0]
		// each column starts where the header's column starts, counted in display cells
		starts := columnStarts(header)
		for _, l := range lines[1:] {
			for i, at := range starts[1:] {
				if at > ansi.StringWidth(l) {
					continue
				}
				before := ansi.Cut(l, at-1, at)
				if strings.TrimSpace(before) != "" {
					t.Errorf("%v: column %d of %q does not start at cell %d", args, i+1, l, at)
				}
			}
		}
	}
}

// columnStarts are the display cells where each word of the line starts after a run of spaces.
func columnStarts(header string) []int {
	var starts []int
	cell, prevSpace := 0, true
	for _, r := range header {
		if r != ' ' && prevSpace {
			starts = append(starts, cell)
		}
		prevSpace = r == ' '
		cell += ansi.StringWidth(string(r))
	}
	return starts
}

func TestListRejectsAnUnknownOutputAndNamesTheFormats(t *testing.T) {
	h := newHarness(t, tableEntries()...)
	err := h.run(t, "list", "-o", "yaml")
	if err == nil || !strings.Contains(err.Error(), "wide") || !strings.Contains(err.Error(), "name") {
		t.Fatalf("%v", err)
	}
}

func TestListShowsThePagesAnEntryIsOnInTheWideTable(t *testing.T) {
	h := newHarness(t, tableEntries()...)
	if err := os.WriteFile(h.cfg, []byte(`{"pages":[{"name":"Mon","groups":["Monitoring"]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.run(t, "list", "-o", "wide"); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(h.out.String(), "\n")
	if !strings.Contains(lines[2], "Mon") || strings.Contains(lines[1], "Mon") {
		t.Fatalf("%q", h.out.String())
	}
}
