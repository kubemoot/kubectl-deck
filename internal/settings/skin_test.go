package settings

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/skin"
)

const skinKey = `"skin"`

func twoSkins() []SkinChoice {
	return []SkinChoice{
		{Name: "nord", Title: "Nord", Source: skin.SourceFolder, Builtin: true, Background: "#2e3440", Text: "#d8dee9"},
		{Name: "mine", Title: "mine", Source: skin.SourceFolder},
	}
}

func TestTheSkinChoiceListsFollowDeckTheSkinsAndAFileInOrder(t *testing.T) {
	r, c, _ := categoryRig(t)
	r.s.opts.Skins = twoSkins
	text := r.do("GET", "/appearance", c, nil, nil).text
	last := -1
	for _, want := range []string{">k9s&#39;s skin (the default)<", ">deck&#39;s own colors<", ">Nord (your k9s copy)<", ">mine (k9s folder)<", ">A skin file...<"} {
		at := strings.Index(text, want)
		if at <= last {
			t.Fatalf("%s at %d, after %d", want, at, last)
		}
		last = at
	}
	// A swatch says its color in words and the settings page allows no inline style.
	for _, want := range []string{`fill="#2e3440"`, "<code>#2e3440</code>", "your terminal&#39;s"} {
		if !strings.Contains(text, want) && !strings.Contains(text, strings.ReplaceAll(want, "&#39;", "'")) {
			t.Errorf("lacks %s", want)
		}
	}
	if strings.Contains(text, "style=") {
		t.Error("an inline style is refused by the content security policy")
	}
}

func TestSavingTheSkinChoiceWritesTheSetting(t *testing.T) {
	r, c, csrf := categoryRig(t)
	save := func(mode, path string) reply {
		return r.post("/settings", c, csrf, url.Values{"cat": {"appearance"}, "skinMode": {mode}, "skinPath": {path}})
	}
	for _, tc := range []struct{ mode, path, want string }{
		{"name:dracula", "left over", `"skin": "dracula"`}, {"file", " ~/x.yaml ", `"skin": "~/x.yaml"`},
		{"file", "plain", `"skin": "./plain"`}, {"deck", "", `"skin": "deck"`}, {"k9s", "", ""},
	} {
		if got := save(tc.mode, tc.path); got.status != http.StatusOK {
			t.Fatalf("%s: %d %s", tc.mode, got.status, got.text)
		}
		config := r.config()
		if tc.want == "" && strings.Contains(config, skinKey) || !strings.Contains(config, tc.want) {
			t.Fatalf("%s: %s", tc.mode, config)
		}
	}
	save("file", "team.yaml")
	if text := r.do("GET", "/appearance", c, nil, nil).text; !strings.Contains(text, `value="team.yaml"`) {
		t.Fatal("the path is not shown")
	}
	save("name:gone", "")
	if text := r.do("GET", "/appearance", c, nil, nil).text; !strings.Contains(text, ">gone (not found)<") {
		t.Fatal("a name with no skin is kept in the list")
	}
}

func TestASkinChoiceThatIsIncompleteOrUnknownChangesNothing(t *testing.T) {
	r, c, csrf := categoryRig(t)
	r.seed(`{"skin":"k9s"}`)
	for mode, path := range map[string]string{"file": "  ", "nonsense": "x", "name:": "", "name:a/b": ""} {
		got := r.post("/settings", c, csrf, url.Values{"cat": {"appearance"}, "skinMode": {mode}, "skinPath": {path}})
		if !strings.Contains(got.text, `class="err"`) || !strings.Contains(r.config(), `"skin":"k9s"`) {
			t.Errorf("%s: %d %s", mode, got.status, r.config())
		}
	}
	// A file that says k9s in words keeps saying it.
	r.post("/settings", c, csrf, url.Values{"cat": {"appearance"}, "skinMode": {"k9s"}})
	if !strings.Contains(r.config(), `"skin": "k9s"`) && !strings.Contains(r.config(), `"skin":"k9s"`) {
		t.Fatal(r.config())
	}
}

func TestTheFixedSkinChoicesSayWhoseColorsTheyGive(t *testing.T) {
	var s Server
	for setting, want := range map[string]option{
		"":       {Value: skin.Follow, Label: "k9s's skin (the default)", Selected: true},
		skin.Own: {Value: skin.Own, Label: "deck's own colors", Selected: true},
	} {
		if got := s.newSkinView(setting).Options; !slices.Contains(got, want) {
			t.Errorf("setting %q: %+v", setting, got)
		}
	}
}

func TestThePageNamesTheSkinInUse(t *testing.T) {
	r, c, _ := categoryRig(t)
	r.s.opts.SkinInUse = func(string) []string { return []string{"skin: <dracula>, from k9s"} }
	text := r.do("GET", "/appearance", c, nil, nil).text
	if strings.Index(text, "skin: &lt;dracula&gt;, from k9s") < strings.Index(text, `id="skinMode"`) {
		t.Fatal("the skin in use is not named")
	}
}
