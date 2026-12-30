package settings

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const skinKey = `"skin"`

func TestTheSkinChoiceOffersFollowingK9sFirst(t *testing.T) {
	r, c, _ := categoryRig(t)
	text := r.do("GET", "/appearance", c, nil, nil).text
	follow, own, named := strings.Index(text, "Follow k9s (default)"), strings.Index(text, "deck&#39;s theme"), strings.Index(text, "A named skin or path")
	if follow < 0 || own < follow || named < own {
		t.Fatalf("choices at %d %d %d", follow, own, named)
	}
}

func TestSavingTheSkinChoiceWritesTheSetting(t *testing.T) {
	r, c, csrf := categoryRig(t)
	save := func(mode, name string) reply {
		return r.post("/settings", c, csrf, url.Values{"cat": {"appearance"}, "skinMode": {mode}, "skinName": {name}})
	}
	for _, tc := range []struct{ mode, name, want string }{
		{"named", " dracula ", `"skin": "dracula"`}, {"deck", "left over", `"skin": "deck"`}, {"k9s", "", ""},
	} {
		if got := save(tc.mode, tc.name); got.status != http.StatusOK {
			t.Fatalf("%s: %d %s", tc.mode, got.status, got.text)
		}
		config := r.config()
		if tc.want == "" && strings.Contains(config, skinKey) || !strings.Contains(config, tc.want) {
			t.Fatalf("%s: %s", tc.mode, config)
		}
	}
	save("named", "mine")
	if text := r.do("GET", "/appearance", c, nil, nil).text; !strings.Contains(text, `value="mine"`) {
		t.Fatal("the name is not shown")
	}
}

func TestASkinChoiceThatIsIncompleteOrUnknownChangesNothing(t *testing.T) {
	r, c, csrf := categoryRig(t)
	r.seed(`{"skin":"k9s"}`)
	for mode, name := range map[string]string{"named": "  ", "nonsense": "x"} {
		got := r.post("/settings", c, csrf, url.Values{"cat": {"appearance"}, "skinMode": {mode}, "skinName": {name}})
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

func TestThePageNamesTheSkinInUse(t *testing.T) {
	r, c, _ := categoryRig(t)
	r.s.opts.SkinInUse = func(string) []string { return []string{"skin: <dracula>, from k9s"} }
	if text := r.do("GET", "/appearance", c, nil, nil).text; !strings.Contains(text, "skin: &lt;dracula&gt;, from k9s") {
		t.Fatal("the skin in use is not named")
	}
}
