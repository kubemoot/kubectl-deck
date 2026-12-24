package settings

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func commandForm(name, argv string) url.Values {
	return url.Values{"was": {""}, "name": {name}, "kind": {"command"}, "command": {argv}}
}

func nextPending(t *testing.T, r *rig) *Pending {
	t.Helper()
	select {
	case p := <-r.s.Pending():
		return p
	default:
		t.Fatal("no change is waiting for the terminal")
		return nil
	}
}

func TestAPostAloneCannotAddACommandEntry(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	got := r.post("/entries/save", c, csrf, commandForm("Run", "echo\nhi"))
	if got.status != http.StatusOK || !strings.Contains(got.text, "answer in the terminal") {
		t.Fatalf("%d %s", got.status, got.text)
	}
	if strings.Contains(r.config(), "echo") {
		t.Fatalf("the command was written without the terminal:\n%s", r.config())
	}
	p := nextPending(t, r)
	if p.Prompt() != `Allow command for Run: "echo" "hi"? [y/N]` {
		t.Fatalf("%q", p.Prompt())
	}
	if page := r.do("GET", "/", c, nil, nil).text; !strings.Contains(page, "Waiting for the terminal") || !strings.Contains(page, "Run") {
		t.Fatalf("the page shows it waits:\n%s", page)
	}
	if strings.Contains(r.config(), "echo") {
		t.Fatal("still nothing written")
	}
}

func TestTheTerminalAnswerYesWritesTheCommandAndNoDropsIt(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	r.post("/entries/save", c, csrf, commandForm("Yes", "echo\nyes"))
	r.post("/entries/save", c, csrf, commandForm("No", "echo\nno"))
	yes, no := nextPending(t, r), nextPending(t, r)
	if err := no.Resolve(false); err != nil {
		t.Fatal(err)
	}
	if err := yes.Resolve(true); err != nil {
		t.Fatal(err)
	}
	text := r.config()
	if !strings.Contains(text, `"Yes"`) || !strings.Contains(text, "yes") || strings.Contains(text, `"No"`) {
		t.Fatalf("only the allowed command is written:\n%s", text)
	}
	assertPrivate(t, r.store.Path)
	if err := yes.Resolve(false); err != nil {
		t.Fatal(err)
	}
	if err := no.Resolve(true); err != nil || strings.Contains(r.config(), `"No"`) {
		t.Fatal("an answered request cannot be answered again")
	}
	select {
	case <-r.s.Saved():
	default:
		t.Fatal("allowing a command signals the text UI to reload")
	}
}

func TestChangingAnExistingCommandNeedsTheTerminalAgain(t *testing.T) {
	r := newRig(t)
	r.seed(`{"entries":[{"name":"Run","kind":"command","command":["echo","safe"],"group":"G"}]}`)
	c, csrf := r.signedIn()
	same := url.Values{"was": {"Run"}, "name": {"Run"}, "kind": {"command"}, "command": {"echo\nsafe"}, "group": {"Renamed group"}}
	if got := r.post("/entries/save", c, csrf, same); got.status != http.StatusOK || !strings.Contains(r.config(), "Renamed group") {
		t.Fatalf("an edit that leaves the command alone needs no answer: %d\n%s", got.status, r.config())
	}
	changed := url.Values{"was": {"Run"}, "name": {"Run"}, "kind": {"command"}, "command": {"curl\nhttp://x"}}
	r.post("/entries/save", c, csrf, changed)
	if strings.Contains(r.config(), "curl") {
		t.Fatalf("a changed command was written from the browser:\n%s", r.config())
	}
	if p := nextPending(t, r); !strings.Contains(p.Prompt(), `"curl" "http://x"`) {
		t.Fatal(p.Prompt())
	}
}

func TestACredentialReadFromACommandOrTheEnvironmentNeedsTheTerminal(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	cmd := url.Values{"was": {""}, "name": {"A"}, "kind": {"url"}, "url": {"https://a.example"}, "credSource": {"command"}, "credCommand": {"pass\nshow\na"}}
	env := url.Values{"was": {""}, "name": {"B"}, "kind": {"url"}, "url": {"https://b.example"}, "credSource": {"env"}, "credVariable": {"DECK_B"}}
	r.post("/entries/save", c, csrf, cmd)
	r.post("/entries/save", c, csrf, env)
	if text := r.config(); strings.Contains(text, "pass") || strings.Contains(text, "DECK_B") {
		t.Fatalf("written from the browser:\n%s", text)
	}
	first, second := nextPending(t, r), nextPending(t, r)
	if !strings.Contains(first.Command, `"pass" "show" "a"`) || !strings.Contains(second.Command, "DECK_B") {
		t.Fatalf("%q %q", first.Command, second.Command)
	}
}

func TestTheStaticAndSessionRoutesOfAStoppedServerAreGone(t *testing.T) {
	r := newRig(t)
	r.s.Close()
	<-r.s.Done()
	if _, err := http.Get(r.base + "/static/deck.css"); err == nil {
		t.Fatal("closed")
	}
}

func TestTheCommandFieldsSayTheTerminalAsksAfterSaving(t *testing.T) {
	const hint = "When you save, deck asks you in its terminal to allow this command, so a web page can never add one on its own."
	r := newRig(t)
	c, _ := r.signedIn()
	page := r.do("GET", "/entries?new=1", c, nil, nil).text
	for _, id := range []string{"hint-command", "hint-credCommand"} {
		if !strings.Contains(page, `id="`+id+`">`+hint+"</small>") || !strings.Contains(page, `aria-describedby="`+id+`"`) {
			t.Errorf("no linked hint %s", id)
		}
	}
	for _, label := range []string{"<label>Command, one argument per line <span", "<label>Credential command, one argument per line\n"} {
		if !strings.Contains(page, label) {
			t.Errorf("the page lacks the label %q", label)
		}
	}
	if strings.Contains(page, "needs your answer") {
		t.Error("a label still says an answer is needed now")
	}
}
