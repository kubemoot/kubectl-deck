package settings

import (
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

// schemaWords are fragments of the schema's own text; the page must never show any of them.
var schemaWords = []string{"'not' failed", "does not match pattern", "missing properties", "missing property", "minLength", "^https?", "[^\\x", "/entries/0", "/entries/1", "This value is not accepted"}

func noSchemaText(t *testing.T, page string) {
	t.Helper()
	for _, w := range schemaWords {
		if strings.Contains(page, w) {
			t.Errorf("the page shows schema text %q", w)
		}
	}
	summaryNamesItsFields(t, page)
}

var camelCase = regexp.MustCompile(`[a-z][A-Z]`)

var summaryLine = regexp.MustCompile(`<li><a href="#([^"]+)">([^<]*)</a></li>`)

// summaryNamesItsFields checks the error summary of a page: every line names its field in words with a capital letter
// ("Remote port", never "remotePort" or "entries"), says what to do, and links to a field the page has.
func summaryNamesItsFields(t *testing.T, page string) {
	t.Helper()
	start := strings.Index(page, `id="error-summary"`)
	if start < 0 {
		return
	}
	end := strings.Index(page[start:], "</div>")
	for _, m := range summaryLine.FindAllStringSubmatch(page[start:start+end], -1) {
		checkSummaryLine(t, page, m[1], m[2])
	}
}

func checkSummaryLine(t *testing.T, page, id, text string) {
	t.Helper()
	label, message, ok := strings.Cut(text, ": ")
	if !ok || label == "" || message == "" {
		t.Errorf("the summary line %q is not a field and what to do", text)
		return
	}
	if !startsUpper(label) || label == "Entries" || camelCase.MatchString(label) {
		t.Errorf("the summary names the field %q in words, with a capital letter", label)
	}
	if !startsUpper(message) {
		t.Errorf("the message %q starts with a capital letter", message)
	}
	if !strings.Contains(page, `id="`+id+`"`) {
		t.Errorf("the summary links to #%s, which the page does not have", id)
	}
}

func startsUpper(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return unicode.IsUpper(r)
}

func TestTheKindControlComesFirstAndEachKindShowsOnlyItsFields(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	_ = csrf
	cases := map[string]struct{ shown, hidden []string }{
		entry.KindURL:     {[]string{"url"}, []string{"namespace", "target", "remotePort", "localPort", "path", "command"}},
		entry.KindForward: {[]string{"namespace", "target", "remotePort", "localPort", "path"}, []string{"url", "command"}},
		entry.KindCommand: {[]string{"command"}, []string{"url", "namespace", "target", "remotePort", "localPort", "path"}},
	}
	seeds := map[string]string{
		entry.KindURL:     `{"entries":[{"name":"E","kind":"url","url":"https://a.example"}]}`,
		entry.KindForward: `{"entries":[{"name":"E","kind":"forward","namespace":"n","target":"svc/x","remotePort":"80"}]}`,
		entry.KindCommand: `{"entries":[{"name":"E","kind":"command","command":["echo"]}]}`,
	}
	for kind, want := range cases {
		r.seed(seeds[kind])
		page := r.do("GET", "/entries?item=E", c, nil, nil).text
		if strings.Index(page, `name="kind"`) > strings.Index(page, `name="name"`) {
			t.Errorf("%s: the kind control comes first", kind)
		}
		for _, f := range want.shown {
			if box := fieldBox(page, f); strings.Contains(box, "hidden") || strings.Contains(box, "disabled") {
				t.Errorf("%s: %s is shown: %s", kind, f, box)
			}
		}
		for _, f := range want.hidden {
			if box := fieldBox(page, f); !strings.Contains(box, "hidden") || !strings.Contains(box, "disabled") {
				t.Errorf("%s: %s is hidden and disabled: %s", kind, f, box)
			}
		}
	}
}

// fieldBox is the opening tag of the field's wrapper together with its control's tag.
func fieldBox(page, field string) string {
	i := strings.Index(page, `data-field="`+field+`"`)
	if i < 0 {
		return ""
	}
	rest := page[i:]
	end := strings.Index(rest, "</div>")
	tag := regexp.MustCompile(`^[^>]*>`).FindString(rest)
	control := regexp.MustCompile(`<(input|textarea)[^>]*>`).FindString(rest[:end])
	return tag + control
}

var requiredBy = map[string][]string{
	entry.KindForward: {"namespace", "target", "remotePort"},
	entry.KindURL:     {"url"},
	entry.KindCommand: {"command"},
}

func TestRequiredMarkersFollowTheKind(t *testing.T) {
	r := newRig(t)
	c, _ := r.signedIn()
	seeds := map[string]string{
		entry.KindURL:     `{"entries":[{"name":"E","kind":"url","url":"https://a.example"}]}`,
		entry.KindForward: `{"entries":[{"name":"E","kind":"forward","namespace":"n","target":"svc/x","remotePort":"80"}]}`,
		entry.KindCommand: `{"entries":[{"name":"E","kind":"command","command":["echo"]}]}`,
	}
	for kind := range requiredBy {
		r.seed(seeds[kind])
		page := r.do("GET", "/entries?item=E", c, nil, nil).text
		if !strings.Contains(page, "* required") {
			t.Errorf("%s: the form says what * means", kind)
		}
		for _, f := range []string{"url", "namespace", "target", "remotePort", "command"} {
			checkMarker(t, page, kind, f)
		}
	}
}

// checkMarker checks one field's required attribute and star against the kind.
func checkMarker(t *testing.T, page, kind, f string) {
	t.Helper()
	isReq := slices.Contains(requiredBy[kind], f)
	box := fieldBox(page, f)
	if got := strings.Contains(box, "required"); got != isReq {
		t.Errorf("%s: %s required attribute = %v, want %v: %s", kind, f, got, isReq, box)
	}
	wrapper := page[strings.Index(page, `data-field="`+f+`"`):]
	wrapper = wrapper[:strings.Index(wrapper, "</div>")]
	star := regexp.MustCompile(`<span class="req"( hidden)?>`).FindStringSubmatch(wrapper)
	if star == nil || (star[1] == "") != isReq || !strings.Contains(wrapper, "(required)") {
		t.Errorf("%s: %s needs a star with the words (required) only when required: %s", kind, f, wrapper)
	}
}

func TestSwitchingKindAfterTypingAnotherKindsFieldsSavesOnlyTheChosenKind(t *testing.T) {
	r := newRig(t)
	r.seed(`{"entries":[{"name":"E","kind":"forward","namespace":"n","target":"svc/x","remotePort":"80"}]}`)
	c, csrf := r.signedIn()
	got := r.post("/entries/save", c, csrf, url.Values{"was": {"E"}, "name": {"E"}, "kind": {"url"}, "url": {"https://a.example"},
		"namespace": {"n"}, "target": {"svc/x"}, "remotePort": {"80"}, "command": {"echo"}})
	if got.status != http.StatusOK {
		t.Fatalf("%d\n%s", got.status, got.text)
	}
	text := r.config()
	if !strings.Contains(text, "a.example") || strings.Contains(text, "svc/x") || strings.Contains(text, "echo") {
		t.Fatalf("only the link's fields are saved:\n%s", text)
	}
}

func TestAddressesGetTheirSchemeInTheFormAndTheStoredValueIsShown(t *testing.T) {
	cases := map[string]string{
		"www.yahoo.com":            "https://www.yahoo.com",
		"example.com:8443/x":       "https://example.com:8443/x",
		"192.168.1.5":              "http://192.168.1.5",
		"192.168.1.5:3000/ui":      "http://192.168.1.5:3000/ui",
		"localhost":                "http://localhost",
		"localhost:3000":           "http://localhost:3000",
		"127.0.0.1:9090":           "http://127.0.0.1:9090",
		"::1":                      "http://[::1]",
		"[::1]:3000":               "http://[::1]:3000",
		"https://already.example/": "https://already.example/",
		"http://plain.example":     "http://plain.example",
	}
	for typed, want := range cases {
		r := newRig(t)
		c, csrf := r.signedIn()
		got := r.post("/entries/save", c, csrf, url.Values{"was": {""}, "name": {"E"}, "kind": {"url"}, "url": {typed}})
		if got.status != http.StatusOK || !strings.Contains(r.config(), `"url": "`+want+`"`) {
			t.Errorf("%q: want %s, status %d\n%s", typed, want, got.status, r.config())
			continue
		}
		if typed != want && !strings.Contains(got.text, "Saved as "+want) {
			t.Errorf("%q: the page says what was stored", typed)
		}
	}
}

func TestAnAddressWithUserInfoIsStillRefusedInWords(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	got := r.post("/entries/save", c, csrf, url.Values{"was": {""}, "name": {"E"}, "kind": {"url"}, "url": {"user@example.com"}})
	if got.status != http.StatusUnprocessableEntity || strings.Contains(r.config(), "example.com") {
		t.Fatalf("%d\n%s", got.status, r.config())
	}
	if !strings.Contains(got.text, "user name or password") {
		t.Fatalf("the refusal is said in words:\n%s", got.text)
	}
	noSchemaText(t, got.text)
}

func TestErrorsAreInWordsBesideTheirFieldAndNoSchemaTextReachesThePage(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	cases := []struct {
		form url.Values
		want []string
	}{
		{url.Values{"name": {"E"}, "kind": {"forward"}}, []string{"Enter the namespace of the Service, like monitoring", "Enter the Service name, like grafana", "Enter a port from 1 to 65535"}},
		{url.Values{"name": {"E"}, "kind": {"url"}, "url": {""}}, []string{"Enter an address, like https://example.com"}},
		{url.Values{"name": {"E"}, "kind": {"command"}, "command": {""}}, []string{"Enter the command to run, one argument per line"}},
		{url.Values{"name": {""}, "kind": {"url"}, "url": {"https://a.example"}}, []string{"Enter a name, like Grafana"}},
	}
	for _, tc := range cases {
		tc.form.Set("was", "")
		got := r.post("/entries/save", c, csrf, tc.form)
		if got.status != http.StatusUnprocessableEntity {
			t.Errorf("%v: %d", tc.form, got.status)
		}
		for _, w := range tc.want {
			if !strings.Contains(got.text, w) {
				t.Errorf("%v: lacks %q", tc.form, w)
			}
		}
		noSchemaText(t, got.text)
		if !strings.Contains(got.text, "aria-describedby") {
			t.Errorf("%v: errors are tied to their fields", tc.form)
		}
	}
}

func TestAHandEditedEntryWithMixedFieldsIsSaidInWordsOnThePage(t *testing.T) {
	r := newRig(t)
	r.seed(`{"entries":[{"name":"E","kind":"url","url":"https://a.example","target":"svc/x"}]}`)
	c, _ := r.signedIn()
	page := r.do("GET", "/entries", c, nil, nil).text
	if !strings.Contains(page, "A url entry cannot also have a Service target; remove one.") {
		t.Fatalf("the page says it in words:\n%s", page)
	}
	noSchemaText(t, page)
}
