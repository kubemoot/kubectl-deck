package settings

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/config"
)

const jsonSeed = `{
  "entries": [
    {
      "name": "Docs",
      "kind": "url",
      "url": "https://docs.example"
    }
  ]
}
`

func jsonRig(t *testing.T) (*rig, *http.Cookie, string) {
	t.Helper()
	r := newRig(t)
	r.seed(jsonSeed)
	c, csrf := r.signedIn()
	return r, c, csrf
}

func jsonForm(text string, fp string) url.Values {
	return url.Values{"text": {text}, "fingerprint": {fp}}
}

func TestSyntaxErrorsSayLineColumnAndWhat(t *testing.T) {
	for _, c := range []struct{ name, text, want string }{
		{"a missing comma", "{\n  \"a\": 1\n  \"b\": 2\n}", "line 3, column 3: missing comma"},
		{"a missing comma in a list", "[1 2]", "line 1, column 4: missing comma"},
		{"a trailing comma", "{\n  \"a\": 1,\n}", "line 3, column 1: a name in double quotes is expected here"},
		{"an unclosed bracket", "{\n  \"a\": [1,\n", "the file ends too early"},
		{"single quotes", "{'a': 1}", "line 1, column 2: a name in double quotes is expected here"},
		{"text after the end", "{} x", "line 1, column 4: extra text after the end of the settings"},
		{"a missing colon", "{\"a\" 1}", "line 1, column 6: missing colon after the name"},
		{"an empty file", "  \n", "the file is empty"},
	} {
		ps := checkJSON([]byte(c.text))
		if len(ps) != 1 {
			t.Errorf("%s: %d problems: %v", c.name, len(ps), ps)
			continue
		}
		got := describeProblem(ps[0])
		if !strings.Contains(got, c.want) {
			t.Errorf("%s: %q does not contain %q", c.name, got, c.want)
		}
	}
}

func TestSchemaProblemsAreInWordsWithTheLineOfTheField(t *testing.T) {
	text := "{\n  \"entries\": [\n    {\n      \"name\": \"A\",\n      \"kind\": \"url\",\n      \"url\": \"https://a.example\",\n      \"target\": \"svc/x\"\n    },\n" +
		"    {\n      \"name\": \"B\",\n      \"kind\": \"forward\",\n      \"localPort\": 99999\n    }\n  ],\n  \"extra\": true\n}\n"
	got := map[int]string{}
	for _, p := range checkJSON([]byte(text)) {
		got[p.Line] += p.Text + "|"
		if strings.Contains(p.Text, "jsonschema") || strings.Contains(p.Text, "validation failed") || strings.Contains(p.Text, "/entries") {
			t.Errorf("schema text reached the person: %q", p.Text)
		}
	}
	if !strings.Contains(got[5], "A url entry cannot also have a Service target; remove one.") {
		t.Errorf("the mixed-kind sentence is on the kind line (5): %v", got)
	}
	if !strings.Contains(got[12], "localPort") || !strings.Contains(got[12], "1 to 65535") {
		t.Errorf("the port is on its line (12): %v", got)
	}
	if !strings.Contains(got[15], `"extra" is not a setting deck knows`) {
		t.Errorf("an unknown setting is on its line (15): %v", got)
	}
}

func TestAValidFileHasNoProblemsAndTheCheckFragmentEnablesSave(t *testing.T) {
	r, c, csrf := jsonRig(t)
	ok := r.post("/json/check", c, csrf, jsonForm(jsonSeed, ""))
	if ok.status != http.StatusOK || !strings.Contains(ok.text, "No problems found.") || strings.Contains(ok.text, "disabled") {
		t.Fatalf("%d %s", ok.status, ok.text)
	}
	bad := r.post("/json/check", c, csrf, jsonForm("{\n\"a\": 1\n\"b\": 2}", ""))
	if !strings.Contains(bad.text, `<button type="submit" class="primary" disabled>Save changes</button>`) || !strings.Contains(bad.text, `data-line="3"`) || !strings.Contains(bad.text, "missing comma") {
		t.Fatalf("Save is off and the problem links its line:\n%s", bad.text)
	}
	if !strings.Contains(bad.text, `data-summary="1 problem: line 3, column 1: missing comma"`) {
		t.Errorf("the live region has the summary:\n%s", bad.text)
	}
}

func TestThePageShowsTheWholeFileInTheEditorLastInTheListAndSaysNothingIsMasked(t *testing.T) {
	r, c, _ := jsonRig(t)
	page := r.do("GET", "/json", c, nil, nil).text
	if i, j := strings.Index(page, ">Edit as JSON</a>"), strings.Index(page, ">Discovery</a>"); i < 0 || i < j {
		t.Error("Edit as JSON is the last category")
	}
	for _, want := range []string{`id="json-text"`, `aria-label="settings.json"`, `&#34;url&#34;: &#34;https://docs.example&#34;`, "nothing is hidden here", "Escape, then Tab", "Shift+Tab always leaves"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if !strings.Contains(page, "https://docs.example") || !strings.Contains(page, `name="fingerprint" value="`+fingerprintHex([]byte(jsonSeed))+`"`) {
		t.Error("the text and the fingerprint of the file")
	}
}

func TestSavingValidTextReplacesTheFileAndFormatKeepsTheKeyOrder(t *testing.T) {
	r, c, csrf := jsonRig(t)
	fp := fingerprintHex([]byte(jsonSeed))
	next := `{"entries":[{"name":"Zed","kind":"url","url":"https://z.example"},{"name":"Alpha","kind":"url","url":"https://a.example"}]}`
	got := r.post("/json/save", c, csrf, jsonForm(next, fp))
	if got.status != http.StatusOK {
		t.Fatalf("%d %s", got.status, got.text)
	}
	text := r.config()
	if !strings.Contains(text, "Zed") || strings.Contains(text, "Docs") || strings.Index(text, "Zed") > strings.Index(text, "Alpha") {
		t.Fatalf("the whole file was replaced, in order:\n%s", text)
	}
	if !strings.Contains(got.text, `id="message">Saved<`) {
		t.Error("it says it saved")
	}
	f := r.post("/json/format", c, csrf, jsonForm(`{"z":1,"a":{"y":[1,2],"b":2.50}}`, fp))
	if !strings.Contains(f.text, "&#34;z&#34;: 1,\n  &#34;a&#34;: {\n    &#34;y&#34;: [\n      1,\n      2\n    ],\n    &#34;b&#34;: 2.50\n  }\n}") {
		t.Fatalf("two-space indent, the order and the numbers as written:\n%s", f.text)
	}
	broken := r.post("/json/format", c, csrf, jsonForm(`{"a" 1}`, fp))
	if !strings.Contains(broken.text, `{&#34;a&#34; 1}`) || !strings.Contains(broken.text, "missing colon") {
		t.Fatalf("text that is not JSON stays as typed and says why:\n%s", broken.text)
	}
}

func TestSavingIsRefusedWhileTheTextHasProblemsAndWhenTheFileChanged(t *testing.T) {
	r, c, csrf := jsonRig(t)
	fp := fingerprintHex([]byte(jsonSeed))
	bad := r.post("/json/save", c, csrf, jsonForm(`{"entries":[{"name":"A","kind":"url","url":"https://a.example","target":"svc/x"}]}`, fp))
	if bad.status != http.StatusUnprocessableEntity || !strings.Contains(bad.text, "cannot also have a Service target") || r.config() != jsonSeed {
		t.Fatalf("%d, the file is untouched:\n%s", bad.status, bad.text)
	}
	if err := os.WriteFile(r.store.Path, []byte(`{"banner":"off"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stale := r.post("/json/save", c, csrf, jsonForm(`{"bannerColor":"red"}`, fp))
	if stale.status != http.StatusUnprocessableEntity || !strings.Contains(stale.text, "the file changed on disk") || !strings.Contains(r.config(), `"banner":"off"`) {
		t.Fatalf("%d, the file on disk was not overwritten:\n%s\n%s", stale.status, stale.text, r.config())
	}
	if !strings.Contains(stale.text, "bannerColor") {
		t.Error("the person's text stays on the page")
	}
}

func TestACommandAddedInTheJSONEditorStillNeedsTheTerminal(t *testing.T) {
	r, c, csrf := jsonRig(t)
	fp := fingerprintHex([]byte(jsonSeed))
	next := `{"entries":[{"name":"Run","kind":"command","command":["echo","hi"]}]}`
	got := r.post("/json/save", c, csrf, jsonForm(next, fp))
	if got.status != http.StatusOK || !strings.Contains(got.text, "answer in the terminal") || r.config() != jsonSeed {
		t.Fatalf("%d, not saved before the answer:\n%s", got.status, got.text)
	}
	p := nextPending(t, r)
	if err := p.Resolve(false); err != nil || r.config() != jsonSeed {
		t.Fatal("declined, nothing is written")
	}
	r.post("/json/save", c, csrf, jsonForm(next, fp))
	p = nextPending(t, r)
	if err := p.Resolve(true); err != nil || !strings.Contains(r.config(), `"Run"`) {
		t.Fatalf("allowed: %v\n%s", err, r.config())
	}
	r.seed(jsonSeed)
	r.post("/json/save", c, csrf, jsonForm(next, fp))
	checkStaleAnswer(t, r, nextPending(t, r))
}

// checkStaleAnswer: an answer is not laid over a file that moved after the question.
func checkStaleAnswer(t *testing.T, r *rig, p *Pending) {
	t.Helper()
	if err := os.WriteFile(r.store.Path, []byte(`{"banner":"off"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := p.Resolve(true); err == nil || strings.Contains(r.config(), `"Run"`) {
		t.Fatal("an answer is not laid over a file that moved after the question")
	}
}

func TestAFileThatCannotBeReadIsShownAndRepairedInTheEditor(t *testing.T) {
	r, c, csrf := jsonRig(t)
	broken := "{\n  \"entries\": [\n    {\"name\": \"Docs\" \"kind\": \"url\"}\n  ]\n}\n"
	r.seed(broken)
	page := r.do("GET", "/json", c, nil, nil)
	if page.status != http.StatusOK || !strings.Contains(page.text, "missing comma") || !strings.Contains(page.text, `data-line="3"`) {
		t.Fatalf("%d the broken file with its problem:\n%s", page.status, page.text)
	}
	fixed := `{"entries":[{"name":"Docs","kind":"url","url":"https://docs.example"}]}`
	if got := r.post("/json/save", c, csrf, jsonForm(fixed, fingerprintHex([]byte(broken)))); got.status != http.StatusOK || !strings.Contains(r.config(), "docs.example") {
		t.Fatalf("%d the repaired file is saved:\n%s", got.status, got.text)
	}
}

func TestDeeplyNestedTextFinishesQuickly(t *testing.T) {
	for name, text := range map[string]string{
		"lists":   strings.Repeat("[", 150) + strings.Repeat("]", 150),
		"objects": strings.Repeat(`{"a":`, 150) + "1" + strings.Repeat("}", 150),
	} {
		done := make(chan []jsonProblem, 1)
		go func() { done <- checkJSON([]byte(text)) }()
		select {
		case ps := <-done:
			if len(ps) == 0 {
				t.Errorf("%s: nested settings are not valid settings", name)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: the check did not finish", name)
		}
	}
}

func TestAStaleSaveStaysRefusedWhenTheRedrawnPageIsSavedAgain(t *testing.T) {
	r, c, csrf := jsonRig(t)
	fp := fingerprintHex([]byte(jsonSeed))
	if err := os.WriteFile(r.store.Path, []byte(`{"banner":"off"}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stale := r.post("/json/save", c, csrf, jsonForm(`{"bannerColor":"red"}`, fp))
	if stale.status != http.StatusUnprocessableEntity || !strings.Contains(stale.text, `name="fingerprint" value="`+fp+`"`) {
		t.Fatalf("%d the redrawn page keeps the fingerprint of the version the text was made against", stale.status)
	}
	again := r.post("/json/save", c, csrf, jsonForm(`{"bannerColor":"red"}`, fp))
	if again.status != http.StatusUnprocessableEntity || strings.Contains(r.config(), "bannerColor") {
		t.Fatalf("%d the second save is refused too:\n%s", again.status, r.config())
	}
}

func TestProblemsOfSaysAPlainErrorLineByLineWithItsPathWhenItHasOne(t *testing.T) {
	got := problemsOf(errors.New("/entries/0/url: must be https\n\nthe file is odd\n/mouse: is wrong"))
	want := []pathProblem{{"/entries/0/url", "must be https"}, {"", "the file is odd"}, {"/mouse", "is wrong"}}
	if len(got) != len(want) {
		t.Fatalf("problems: %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("problem %d: %+v, want %+v", i, got[i], want[i])
		}
	}
	if got := problemsOf(errors.New("   ")); len(got) != 0 {
		t.Fatalf("blank lines are no problems: %+v", got)
	}
}

func TestProblemsOfSaysSchemaLinesInWordsAndNeverShowsTheSchemasOwn(t *testing.T) {
	se := &config.SchemaError{
		Plain:  []string{"/entries/0: an entry needs a name"},
		Detail: []string{"/entries/0: missing properties: 'name'", "/: additional properties 'colour' not allowed", "/mouse: 'not' failed"},
	}
	got := problemsOf(se)
	text := fmt.Sprint(got)
	for _, want := range []string{"an entry needs a name", `"name" is missing`, `"colour" is not a setting deck knows`} {
		if !strings.Contains(text, want) {
			t.Errorf("the problems lack %q: %s", want, text)
		}
	}
	if strings.Contains(text, "'not' failed") || strings.Contains(text, "missing propert") {
		t.Errorf("the schema's own words are not shown: %s", text)
	}
}

func TestLineOfFindsThePathOrItsNearestParentAndZeroForNone(t *testing.T) {
	data := []byte("{\n  \"a\": 1,\n  \"b\": {\n    \"c\": 2\n  }\n}\n")
	at := map[string]int{"": 0, "/a": 4, "/b": 15, "/b/c": 30}
	for _, c := range []struct {
		path string
		want int
	}{{"", 0}, {"/a", 2}, {"/b", 3}, {"/b/c", 4}, {"/b/missing", 3}} {
		if got := lineOf(data, at, c.path); got != c.want {
			t.Errorf("line of %q is %d, want %d", c.path, got, c.want)
		}
	}
	if got := lineOf(data, map[string]int{"/a": 9999}, "/a"); got != 1+bytes.Count(data, []byte("\n")) {
		t.Errorf("an offset past the end counts to the last line: %d", got)
	}
}

func TestPlainIOErrorNamesTheCauseWithoutThePath(t *testing.T) {
	_, err := os.ReadFile(filepath.Join(t.TempDir(), "secret-folder", "settings.json"))
	got := plainIOError(fmt.Errorf("wrapped: %w", err))
	if !strings.HasPrefix(got, "the settings file could not be read or written: ") || strings.Contains(got, "secret-folder") {
		t.Errorf("the cause is named and the path is not: %q", got)
	}
	if got := plainIOError(errors.New("disk on fire\x1b[31m")); strings.ContainsRune(got, 0x1b) || !strings.Contains(got, "disk on fire") {
		t.Errorf("an error that is no path error is cleaned and shown: %q", got)
	}
}
