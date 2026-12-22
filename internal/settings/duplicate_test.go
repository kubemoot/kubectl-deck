package settings

import (
	"net/url"
	"regexp"
	"strings"
	"testing"
)

const dupSeed = `{"entries":[
{"name":"Dash","kind":"url","url":"https://a.example","group":"Tools","key":"w","user":"admin","credential":{"source":"secret","namespace":"ns","name":"sec","key":"pw"}},
{"name":"Other","kind":"url","url":"https://b.example"}]}`

func TestDuplicateOpensTheNewEntryFormFilledWithACopy(t *testing.T) {
	r := newRig(t)
	r.seed(dupSeed)
	c, _ := r.signedIn()
	page := r.do("GET", "/entries?new=1&dup=Dash", c, nil, nil).text
	for _, want := range []string{`value="Dash copy"`, `value="https://a.example"`, `value="Tools"`, `value="admin"`, `value="sec"`, `name="after" value="Dash"`, `name="was" value=""`} {
		if !strings.Contains(page, want) {
			t.Errorf("the copy lacks %s", want)
		}
	}
	if regexp.MustCompile(`name="key" [^>]*value="w"`).MatchString(page) {
		t.Error("the hotkey is not copied: hotkeys are unique")
	}
	if !strings.Contains(r.do("GET", "/entries?item=Dash", c, nil, nil).text, "Duplicate") {
		t.Error("the entry form and list offer Duplicate")
	}
}

func TestTheCopyNameIsMadeUnique(t *testing.T) {
	r := newRig(t)
	r.seed(`{"entries":[{"name":"Dash","kind":"url","url":"https://a.example"},{"name":"Dash copy","kind":"url","url":"https://a.example"}]}`)
	c, _ := r.signedIn()
	if page := r.do("GET", "/entries?new=1&dup=Dash", c, nil, nil).text; !strings.Contains(page, `value="Dash copy 2"`) {
		t.Fatalf("%s", page)
	}
}

func TestSavingACopyPlacesItAfterTheOriginalWithoutAHotkeyOrACredentialValue(t *testing.T) {
	r := newRig(t)
	r.seed(dupSeed)
	c, csrf := r.signedIn()
	form := url.Values{"was": {""}, "after": {"Dash"}, "name": {"Dash copy"}, "kind": {"url"}, "url": {"https://a.example"}, "group": {"Tools"},
		"user": {"admin"}, "key": {""}, "credSource": {"secret"}, "credNamespace": {"ns"}, "credName": {"sec"}, "credKey": {"pw"}}
	r.post("/entries/save", c, csrf, form)
	// A credential reference is a new place the credential is sent: the terminal must answer first.
	if strings.Contains(r.config(), "Dash copy") {
		t.Fatal("saved without the terminal")
	}
	p := nextPending(t, r)
	if err := p.Resolve(true); err != nil {
		t.Fatal(err)
	}
	text := r.config()
	i, j, k := strings.Index(text, `"Dash"`), strings.Index(text, `"Dash copy"`), strings.Index(text, `"Other"`)
	if i < 0 || i >= j || j >= k {
		t.Fatalf("the copy sits right after the original:\n%s", text)
	}
	if strings.Count(text, `"key": "w"`) != 1 {
		t.Fatalf("one hotkey only:\n%s", text)
	}
	if !regexp.MustCompile(`"entries": \[\s*"Dash",\s*"Dash copy"`).MatchString(text) {
		t.Fatalf("the copy follows the original in the order of their group:\n%s", text)
	}
}

func TestACopiedCommandStillNeedsTheTerminalsAnswer(t *testing.T) {
	r := newRig(t)
	r.seed(`{"entries":[{"name":"Run","kind":"command","command":["echo","hi"]}]}`)
	c, csrf := r.signedIn()
	r.post("/entries/save", c, csrf, url.Values{"was": {""}, "after": {"Run"}, "name": {"Run copy"}, "kind": {"command"}, "command": {"echo\nhi"}})
	if strings.Contains(r.config(), "Run copy") {
		t.Fatal("a copied command is not saved without the terminal")
	}
	nextPending(t, r)
}
