package report

import (
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"
)

func facts() Facts {
	return Facts{Version: "v1.2.3", Commit: "abc1234", Date: "2026-12-20", GOOS: "linux", GOARCH: "amd64", Install: InstallKrew,
		Term: "xterm-256color", WSL: true, Kubernetes: "v1.35.1", Where: WhereMenu}
}

func queryOf(t *testing.T, link string) url.Values {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query()
}

func TestTheURLHoldsOnlyTheAllowedFieldsForEachForm(t *testing.T) {
	for _, k := range []Kind{Bug, Feature} {
		link, err := URL("https://github.com/kubemoot/kubectl-deck", k, facts())
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(link, "https://github.com/kubemoot/kubectl-deck/issues/new?template="+k.Template()) {
			t.Fatalf("%s", link)
		}
		q := queryOf(t, link)
		for key := range q {
			if key != "template" && !slices.Contains(k.Allowed(), key) {
				t.Errorf("%s: the field %q is not allowed", k.Template(), key)
			}
		}
	}
	q := queryOf(t, mustURL(t, Bug))
	want := map[string]string{FieldVersion: "v1.2.3 (commit abc1234, built 2026-12-20)", FieldPlatform: "linux/amd64", FieldInstall: "krew",
		FieldKubernetes: "v1.35.1", FieldTerminal: "TERM=xterm-256color, WSL yes", FieldWhere: WhereMenu}
	for k, v := range want {
		if q.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, q.Get(k), v)
		}
	}
}

func mustURL(t *testing.T, k Kind) string {
	t.Helper()
	link, err := URL("https://github.com/kubemoot/kubectl-deck", k, facts())
	if err != nil {
		t.Fatal(err)
	}
	return link
}

func TestAContextOrClusterAddressNeverAppears(t *testing.T) {
	// Facts has no field for them, so the only way in is a value of an allowed field; the build metadata is not one.
	f := facts()
	for _, k := range []Kind{Bug, Feature} {
		text := Text(k, f) + mustURL(t, k)
		for _, secret := range []string{"prod-context", "https://api.prod.example:6443", "admin", "team-ns", "Grafana"} {
			if strings.Contains(text, secret) {
				t.Errorf("%q is in the report", secret)
			}
		}
	}
}

func TestEverythingIsURLEncodedAndControlCharactersAreDropped(t *testing.T) {
	f := facts()
	f.Term = "x&template=evil #y\x1b[2J"
	link := mustURL2(t, f)
	if strings.Contains(link, " ") || strings.Contains(link, "#") || strings.Contains(link, "\x1b") || strings.Count(link, "template=") != 1 {
		t.Fatalf("%s", link)
	}
	if got := queryOf(t, link).Get(FieldTerminal); !strings.Contains(got, "x&template=evil #y[2J") {
		t.Fatalf("the value round-trips through the encoding: %q", got)
	}
}

func mustURL2(t *testing.T, f Facts) string {
	t.Helper()
	link, err := URL("https://github.com/kubemoot/kubectl-deck/", Bug, f)
	if err != nil {
		t.Fatal(err)
	}
	return link
}

func TestTheURLIsCappedAndEmptyFieldsAreLeftOut(t *testing.T) {
	f := facts()
	f.Kubernetes = strings.Repeat("é", 5000)
	f.Term = strings.Repeat("&", 5000)
	link := mustURL2(t, f)
	if len(link) > MaxURL {
		t.Fatalf("%d", len(link))
	}
	bare := queryOf(t, mustURL2(t, Facts{Version: "v1", GOOS: "linux", GOARCH: "arm64"}))
	if bare.Has(FieldInstall) || bare.Has(FieldKubernetes) || bare.Has(FieldWhere) || bare.Get(FieldPlatform) != "linux/arm64" {
		t.Fatalf("%v", bare)
	}
}

func TestTheRepositoryMustBeAWebAddress(t *testing.T) {
	for _, bad := range []string{"", "file:///etc", "javascript:alert(1)", "https://user:pw@github.com/x", "github.com/x"} {
		if _, err := URL(bad, Bug, facts()); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestInstallMethodFromThePathOfTheBinary(t *testing.T) {
	for path, want := range map[string]string{
		"/home/u/.krew/bin/kubectl-deck": InstallKrew, "/opt/homebrew/Cellar/kubectl-deck/1/bin/kubectl-deck": "",
		"/home/u/go/bin/kubectl-deck": InstallGo, "C:\\Users\\u\\go\\bin\\kubectl-deck.exe": InstallGo, "/usr/local/bin/kubectl-deck": "",
	} {
		if got := InstallMethod(path); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
}

func loadTemplate(t *testing.T, name string) map[string][]string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", ".github", "ISSUE_TEMPLATE", name))
	if err != nil {
		t.Fatal(err)
	}
	var tpl struct {
		Body []struct {
			Type       string `json:"type"`
			ID         string `json:"id"`
			Attributes struct {
				Options []any `json:"options"`
			} `json:"attributes"`
		} `json:"body"`
	}
	if err := yaml.Unmarshal(data, &tpl); err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, b := range tpl.Body {
		if b.ID == "" {
			continue
		}
		var opts []string
		for _, o := range b.Attributes.Options {
			if s, ok := o.(string); ok {
				opts = append(opts, s)
			}
		}
		out[b.ID] = opts
	}
	return out
}

func TestEveryFieldIdThePrefillUsesExistsInItsTemplate(t *testing.T) {
	for _, k := range []Kind{Bug, Feature} {
		ids := loadTemplate(t, k.Template())
		for _, id := range k.Allowed() {
			if _, ok := ids[id]; !ok {
				t.Errorf("%s has no field %q", k.Template(), id)
			}
		}
		for _, f := range Fields(k, facts()) {
			if _, ok := ids[f.ID]; !ok {
				t.Errorf("%s: the prefill uses %q", k.Template(), f.ID)
			}
		}
	}
}

func TestEveryDropdownValueThePrefillCanSendIsAnOptionOfTheForm(t *testing.T) {
	bug, feature := loadTemplate(t, Bug.Template()), loadTemplate(t, Feature.Template())
	for _, w := range []string{WhereMenu, WhereSettings, WhereCommand, WhereForward, WhereCredShell} {
		if !slices.Contains(bug[FieldWhere], w) || !slices.Contains(feature[FieldArea], w) {
			t.Errorf("%q is not a choice of both forms", w)
		}
	}
	for _, m := range []string{InstallArchive, InstallKrew, InstallGo} {
		if !slices.Contains(bug[FieldInstall], m) {
			t.Errorf("%q is not an install choice", m)
		}
	}
	if !slices.Equal(bug[FieldWhere], feature[FieldArea]) {
		t.Fatalf("where and area have the same choices:\n%v\n%v", bug[FieldWhere], feature[FieldArea])
	}
}
