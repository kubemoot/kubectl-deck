package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/kubemoot/kubectl-deck/internal/banner"
)

func headerModel(w, h int) (Model, *fakeCtl) {
	c := &fakeCtl{rows: richRows(), changes: make(chan struct{}, 1), tabs: []string{"Kubernetes", "Lab"}, user: "admin", k8s: "v1.35.1"}
	m := New(context.Background(), c).WithOptions(Options{Banner: true, Mouse: true, Version: "v0.1.0", Repository: "https://example.org/repo"})
	return sized(m, w, h), c
}

// firstLines is the first n lines of the view as text with the trailing spaces trimmed.
func firstLines(m Model, n int) string {
	lines := strings.Split(viewText(m), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	return strings.Join(lines[:n], "\n")
}

func TestTheHeaderAtThreeWidths(t *testing.T) {
	const rule = "─ Kubernetes [3]  Lab  "
	cases := []struct {
		name string
		w    int
		want string
	}{
		{"narrow: no banner, the hints shrink to ? help", 80, `Context prod[2J                               ? help
Cluster k.example
User    admin
deck    v0.1.0
K8s     v1.35.1
Page    Kubernetes
` + rule + strings.Repeat("─", 80-len([]rune(rule)))},
		{"medium: the key hints, no banner", 100, `Context prod[2J                               enter Open                 h Hide
Cluster k.example                             ^↵ o Favorite              d Delete
User    admin                                 / Filter                   s Settings
deck    v0.1.0                                tab Page                   m Mouse on/off
K8s     v1.35.1                               ↑↓ j/k Select              ? Help
Page    Kubernetes                            J/K ⇧↑↓ Reorder            q Quit
` + rule + strings.Repeat("─", 100-len([]rune(rule)))},
	}
	for _, c := range cases {
		m, _ := headerModel(c.w, 40)
		if got := firstLines(m, 7); got != c.want {
			t.Errorf("%s:\n%s\nwant:\n%s", c.name, got, c.want)
		}
	}
	wide, _ := headerModel(160, 40)
	top := strings.Split(firstLines(wide, 7), "\n")
	art := banner.Neon().Plain()
	for i, a := range art {
		if !strings.HasSuffix(top[i], strings.TrimRight(a, " ")) {
			t.Errorf("wide: line %d lacks the banner %q:\n%s", i+1, a, strings.Join(top, "\n"))
		}
	}
	if !strings.Contains(top[0], "enter Open") || !strings.Contains(top[3], "v0.1.0") {
		t.Errorf("wide keeps the hints and the version:\n%s", strings.Join(top, "\n"))
	}
}

func TestAShortTerminalHasAOneLineHeader(t *testing.T) {
	m, _ := headerModel(130, 20)
	out := viewText(m)
	first := strings.Split(out, "\n")[0]
	if !strings.Contains(first, "Context prod") || !strings.Contains(first, "Page Kubernetes") || !strings.Contains(first, "? help") {
		t.Fatalf("one line with the context, the page and the way to the help:\n%s", out)
	}
	if strings.Contains(out, "Cluster") || strings.Contains(out, "enter Open") {
		t.Fatalf("nothing else is in the header:\n%s", out)
	}
	if !strings.HasPrefix(strings.Split(out, "\n")[1], "─ Kubernetes") {
		t.Fatalf("the rule with the tabs follows:\n%s", out)
	}
}

func TestTheContextIsAmberAndSaysMovedWhenTheKubeconfigMoved(t *testing.T) {
	m, c := headerModel(130, 40)
	if strings.Contains(viewText(m), "(pinned") || strings.Contains(viewText(m), "moved") {
		t.Fatal("pinned while nothing moved")
	}
	c.notice = "current context is now staging; deck stays on prod"
	next, _ := m.Update(tickMsg{})
	if !strings.Contains(viewText(next.(Model)), "(kubeconfig moved)") {
		t.Fatalf("the marker says it moved:\n%s", viewText(next.(Model)))
	}
}

func TestTheRuleLineCountsTheOpenPageAndDimsTheOthers(t *testing.T) {
	m, _ := headerModel(130, 40)
	if !strings.Contains(viewText(m), "─ Kubernetes [3]  Lab  ") {
		t.Fatalf("%s", firstLines(m, 8))
	}
	m, _ = press(m, "tab")
	if !strings.Contains(viewText(m), "─ Kubernetes  Lab [3]  ") {
		t.Fatalf("%s", firstLines(m, 8))
	}
}

func hitOf(t *testing.T, m Model, kind hitKind, match func(hit) bool) hit {
	t.Helper()
	for _, h := range m.screen().hits {
		if h.kind == kind && match(h) {
			return h
		}
	}
	t.Fatalf("no such region of kind %d", kind)
	return hit{}
}

func TestClickingTheBannerOpensItsLinkAndTheVersionTheReleases(t *testing.T) {
	m, c := headerModel(130, 40)
	banner := hitOf(t, m, hitRepo, func(h hit) bool { return h.x0 > 100 })
	ver := hitOf(t, m, hitRelease, func(h hit) bool { return h.x0 > 100 })
	if ver.y != banner.y+banner.h || ver.h != 1 {
		t.Fatalf("the version line is the row under the banner: banner %+v version %+v", banner, ver)
	}
	clickBannerRows(t, m, banner)
	if c.bannerOpens != banner.h || c.releaseOpens != 0 || c.repoOpens != 0 {
		t.Fatalf("banner clicks opened the banner link %d times, the repository %d and the releases %d", c.bannerOpens, c.repoOpens, c.releaseOpens)
	}
	c.bannerOpens = 0
	clickVersion(t, m, c, ver)
	if _, cmd := m.Update(click(banner.x0-3, banner.y)); cmd != nil {
		t.Fatal("beside the banner nothing happens")
	}
}

func clickVersion(t *testing.T, m Model, c *fakeCtl, ver hit) {
	t.Helper()
	next, cmd := m.Update(click(ver.x0+1, ver.y))
	if cmd == nil || !next.(Model).busy {
		t.Fatal("a click on the version opens the releases")
	}
	msg, ok := cmd().(openedMsg)
	if !ok || msg.err != nil || c.releaseOpens != 1 || c.repoOpens != 0 || !strings.Contains(msg.res.Message, "https://example.org/repo/releases") {
		t.Fatalf("%+v releases=%d repo=%d", msg, c.releaseOpens, c.repoOpens)
	}
}

func clickBannerRows(t *testing.T, m Model, banner hit) {
	t.Helper()
	for y := banner.y; y < banner.y+banner.h; y++ {
		next, cmd := m.Update(click(banner.x0+2, y))
		if cmd == nil || !next.(Model).busy {
			t.Fatalf("a click on banner row %d opens the repository", y)
		}
		cmd()
	}
}

func TestClickingTheVersionInTheFactsColumnOpensTheReleases(t *testing.T) {
	c := &fakeCtl{rows: richRows(), changes: make(chan struct{}, 1), user: "admin", k8s: "v1.35.1"}
	m := sized(New(context.Background(), c).WithOptions(Options{Banner: false, Mouse: true, Version: "v0.1.0", Repository: "https://example.org/repo"}), 100, 40)
	ver := hitOf(t, m, hitRelease, func(h hit) bool { return h.x0 < 20 })
	next, cmd := m.Update(click(ver.x0, ver.y))
	if cmd == nil || !next.(Model).busy {
		t.Fatal("a click on the version in the facts column opens the releases when there is no banner")
	}
	cmd()
	if c.releaseOpens != 1 || c.repoOpens != 0 {
		t.Fatalf("releases=%d repo=%d", c.releaseOpens, c.repoOpens)
	}
}

func TestTheVKeyInTheHelpOpensTheReleases(t *testing.T) {
	m, c := headerModel(130, 40)
	m, _ = press(m, "?")
	next, cmd := press(m, "v")
	if cmd == nil || next.help {
		t.Fatal("v opens the releases and closes the help")
	}
	cmd()
	if c.releaseOpens != 1 {
		t.Fatalf("opened %d times", c.releaseOpens)
	}
}

func TestTheHelpScreensRepositoryLineSaysWhatItOpensAndItIsClickable(t *testing.T) {
	m, c := headerModel(130, 40)
	m, _ = press(m, "?")
	lines := strings.Split(viewText(m), "\n")
	repo := hitOf(t, m, hitRepo, func(h hit) bool { return h.x0 < 20 && h.y > 6 })
	if first := lines[repo.y]; !strings.Contains(first, "Keys") || !strings.Contains(first, "o opens the deck repository on GitHub, v its releases") {
		t.Fatalf("the help's repository line says what o and v open: %q", first)
	}
	next, cmd := m.Update(click(repo.x0, repo.y))
	if cmd == nil || next.(Model).help {
		t.Fatal("the click opens the repository and closes the help")
	}
	cmd()
	if c.repoOpens != 1 {
		t.Fatalf("opened %d times", c.repoOpens)
	}
	if next, _ := m.Update(click(60, 10)); !next.(Model).help {
		t.Fatal("a click elsewhere leaves the help open")
	}
	if _, cmd := press(m, "o"); cmd == nil {
		t.Fatal("the o key still opens it")
	}
}

func TestEveryHeaderHintIsClickableAndAClickPressesItsKey(t *testing.T) {
	m, _ := headerModel(130, 40)
	want := map[string]bool{keyEnter: true, keyFilter: true, "tab": true, "h": true, "m": true, "d": true, keySettings: true, keyHelp: true, keyQuit: true, "n": true, "w": true}
	got := map[string]bool{}
	for _, h := range m.screen().hits {
		if h.kind == hitFooter {
			got[h.key] = true
			if h.y >= 6 {
				t.Errorf("hint %q is below the header", h.key)
			}
		}
	}
	for k := range want {
		if !got[k] {
			t.Errorf("no hit area for the hint %q", k)
		}
	}
	filter := hitOf(t, m, hitFooter, func(h hit) bool { return h.key == keyFilter })
	next, _ := m.Update(click(filter.x0, filter.y))
	if !next.(Model).filtering {
		t.Fatal("clicking / Filter starts the filter")
	}
}

func TestTheRuleLinesTabsAreClickable(t *testing.T) {
	m, c := headerModel(130, 40)
	lab := hitOf(t, m, hitTab, func(h hit) bool { return h.arg == 1 })
	next, _ := m.Update(click(lab.x0, lab.y))
	if next.(Model).page != 1 || len(c.pageSet) != 1 || c.pageSet[0] != 1 {
		t.Fatalf("page %d", next.(Model).page)
	}
}

func TestTheVersionAppearsExactlyOnceInEveryHeaderForm(t *testing.T) {
	forms := map[string]struct {
		banner bool
		w, h   int
	}{
		"wide with the banner":         {true, 130, 40},
		"medium without the banner":    {false, 100, 40},
		"narrow":                       {true, 70, 40},
		"compact, a short terminal":    {true, 130, 14},
		"banner off, wide":             {false, 130, 40},
		"banner on, too short for art": {true, 100, 20},
	}
	for name, f := range forms {
		c := &fakeCtl{rows: richRows(), changes: make(chan struct{}, 1), tabs: []string{"Kubernetes", "Lab"}, user: "admin", k8s: "v1.35.1"}
		m := sized(New(context.Background(), c).WithOptions(Options{Banner: f.banner, Mouse: true, Version: "v0.1.0", Repository: "https://example.org/repo"}), f.w, f.h)
		lines := strings.Split(viewText(m), "\n")
		head := strings.Join(lines[:min(len(lines), 9)], "\n")
		if got := strings.Count(head, "v0.1.0"); got != 1 {
			t.Errorf("%s: the version shows %d times in the header:\n%s", name, got, head)
		}
	}
}

// goldenHeader compares the header's first rows with testdata/<name>; DECK_UPDATE_GOLDEN=1 rewrites the file.
func goldenHeader(t *testing.T, name string, m Model, rows int) {
	t.Helper()
	got := firstLines(m, rows) + "\n"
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

func TestTheBuiltInBannerIsNeonNarrowOrNoneByTheRoomTheHeaderHas(t *testing.T) {
	neon, narrow := banner.Neon().Plain(), banner.Default().Plain()
	has := func(m Model, art []string) bool {
		return strings.Contains(viewText(m), strings.TrimRight(art[0], " "))
	}
	big, _ := headerModel(160, 40)
	if !has(big, neon) || has(big, narrow) {
		t.Fatal("160x40: the Neon banner")
	}
	mid, _ := headerModel(125, 30)
	if has(mid, neon) || !has(mid, narrow) {
		t.Fatal("125x30: the narrow banner")
	}
	none, _ := headerModel(100, 24)
	if has(none, neon) || has(none, narrow) {
		t.Fatal("100x24: no banner")
	}
	goldenHeader(t, "header_neon_160x40.txt", big, 8)
	goldenHeader(t, "header_narrow_125x30.txt", mid, 6)
	goldenHeader(t, "header_none_100x24.txt", none, 7)
}

func TestTheBannerRoomRuleComesFromTheSizesOfTheArt(t *testing.T) {
	neon, narrow := banner.Neon(), banner.Default()
	if neon.Width() != 27 || narrow.Width() != 16 || len(neon.Lines) != 3 || len(narrow.Lines) != 3 {
		t.Fatalf("the art is %dx%d and %dx%d", len(neon.Lines), neon.Width(), len(narrow.Lines), narrow.Width())
	}
	m0, _ := headerModel(160, 50)
	neonAt := m0.besideBannerWidth(len(neon.Lines)+1) + neon.Width()
	narrowAt := m0.besideBannerWidth(len(narrow.Lines)+1) + narrow.Width()
	if narrowAt >= neonAt || narrowAt != m0.bannerMinWidth() {
		t.Fatalf("narrow from %d, Neon from %d, the header starts at %d", narrowAt, neonAt, m0.bannerMinWidth())
	}
	for width, want := range map[int]string{neonAt: "neon", neonAt - 1: "narrow", narrowAt: "narrow", narrowAt - 1: ""} {
		m, _ := headerModel(width, 50)
		if got := bannerShown(viewText(m)); got != want {
			t.Errorf("width %d: banner %q, want %q", width, got, want)
		}
	}
}

// bannerShown says which built-in banner a screen holds: "neon", "narrow" or "".
func bannerShown(out string) string {
	switch {
	case strings.Contains(out, strings.TrimRight(banner.Neon().Plain()[0], " ")):
		return "neon"
	case strings.Contains(out, strings.TrimRight(banner.Default().Plain()[0], " ")):
		return "narrow"
	}
	return ""
}

func TestTheNeonBannerNeverTakesTheRowsTheListNeeds(t *testing.T) {
	for h := 24; h <= 40; h++ {
		m, _ := headerModel(160, h)
		neon := strings.Contains(viewText(m), strings.TrimRight(banner.Neon().Plain()[0], " "))
		if list := h - len(banner.Neon().Lines) - 1 - 1 - 2; neon != (list >= minListRows) {
			t.Errorf("height %d: Neon %v with %d list rows", h, neon, list)
		}
	}
}

func TestTheNeonBannerReadsWithoutColorAndOnALightTerminal(t *testing.T) {
	art := banner.Neon().Plain()
	for _, o := range []Options{{Banner: true, Version: "v1"}, {Banner: true, Color: true, Version: "v1"}, {Banner: true, Color: true, Dark: true, Version: "v1"}} {
		m := sized(New(context.Background(), &fakeCtl{rows: richRows(), changes: make(chan struct{}, 1)}).WithOptions(o), 160, 40)
		lines := strings.Split(ansi.Strip(m.View().Content), "\n")
		for i, a := range art {
			if !strings.HasSuffix(strings.TrimRight(lines[i], " "), strings.TrimRight(a, " ")) {
				t.Fatalf("%+v line %d lacks %q:\n%s", o, i+1, a, strings.Join(lines[:9], "\n"))
			}
		}
		for _, gone := range []string{"\x1b[0;97m", "\x1b[0;37m", "\x1b[0;92m", "\x1b[0;32m"} {
			if !o.Dark && o.Color && strings.Contains(m.View().Content, gone) {
				t.Errorf("the pale colors of the art are gone on a light terminal: %q", gone)
			}
		}
		if !o.Color && m.View().Content != ansi.Strip(m.View().Content) {
			t.Error("no color, no escapes")
		}
	}
}

func TestTheContextSaysWhereItCameFromOnlyWhenItWasNotTheKubeconfig(t *testing.T) {
	for from, want := range map[string]string{"": "Context docker-desktop\n", "from --context": "(from --context)", "switched in deck": "(switched in deck)"} {
		c := &fakeCtl{rows: rows(), changes: make(chan struct{}, 1), hdr: &Header{Context: "docker-desktop", Cluster: "https://k.example", ContextFrom: from}}
		out := viewText(sized(New(context.Background(), c), 100, 30))
		if from == "" && (strings.Contains(out, "pinned") || strings.Contains(out, "(")) && strings.Contains(out, "Context docker-desktop (") {
			t.Errorf("the kubeconfig's own context needs no note:\n%s", out)
		}
		if from != "" && !strings.Contains(out, want) {
			t.Errorf("%q lacks %q", from, want)
		}
		if strings.Contains(out, "(pinned") {
			t.Errorf("\"pinned\" explained nothing:\n%s", out)
		}
	}
}
