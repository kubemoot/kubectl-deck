package menu

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
)

const hostile = "\x1b]52;c;ZXZpbA==\x07evil\u202e"

func hostileEntry() entry.Entry {
	return entry.Entry{
		Name: "n" + hostile, Group: "g" + hostile, Description: "d" + hostile, Kind: entry.KindForward,
		Namespace: "ns" + hostile, Target: "svc/t" + hostile, RemotePort: "p" + hostile,
		Disabled: "x" + hostile, Refused: "r" + hostile, Source: "s" + hostile,
		Credential: &entry.Credential{Source: "c" + hostile},
	}
}

func TestEveryRowStringIsSanitized(t *testing.T) {
	row := NewRow(hostileEntry(), forward.Status{State: "up" + hostile, Reason: "why" + hostile})
	v := reflect.ValueOf(row)
	for i := 0; i < v.NumField(); i++ {
		f := v.Field(i)
		if f.Kind() != reflect.String {
			continue
		}
		if s := f.String(); strings.ContainsAny(s, "\x1b\x07\u202e") {
			t.Errorf("field %s is not sanitized: %q", v.Type().Field(i).Name, s)
		}
	}
}

func TestRowFromEachKind(t *testing.T) {
	cases := []struct {
		e     entry.Entry
		where string
	}{
		{entry.Entry{Name: "a", Kind: entry.KindForward, Namespace: "mon", Target: "svc/g", RemotePort: "http"}, "mon/svc/g :http"},
		{entry.Entry{Name: "b", Kind: entry.KindURL, URL: "https://x.example"}, "https://x.example"},
		{entry.Entry{Name: "c", Kind: entry.KindCommand, Argv: []string{"code", "/w"}}, "code /w"},
		{entry.Entry{Name: "d"}, ""},
	}
	for _, c := range cases {
		if got := NewRow(c.e, forward.Status{}).Where; got != c.where {
			t.Errorf("%s: %q", c.e.Name, got)
		}
	}
}

func TestOpenableEditableAndCredentialLabel(t *testing.T) {
	r := NewRow(entry.Entry{Name: "a", Source: entry.SourceFile, Credential: &entry.Credential{Source: entry.CredSecret}}, forward.Status{})
	if !r.Openable || !r.Editable || r.Credential != "secret" {
		t.Fatalf("%+v", r)
	}
	r = NewRow(entry.Entry{Name: "a", Disabled: "other context", Credential: &entry.Credential{Source: entry.CredNone}}, forward.Status{})
	if r.Openable || r.Editable || r.Credential != "" {
		t.Fatalf("%+v", r)
	}
}

func TestRowsUsesTheStatusLookup(t *testing.T) {
	es := []entry.Entry{{Name: "a"}, {Name: "b"}}
	rows := Rows(es, func(e entry.Entry) forward.Status {
		if e.Name == "b" {
			return forward.Status{State: forward.Up}
		}
		return forward.Status{}
	})
	if rows[0].Status != "" || rows[1].Status != "up" {
		t.Fatalf("%+v", rows)
	}
	if got := Rows(es, nil); got[0].Status != "" {
		t.Fatal("a nil lookup means no status")
	}
}

func TestLineIsOnePlainLine(t *testing.T) {
	line := NewRow(hostileEntry(), forward.Status{State: forward.Lost, Reason: "gone"}).Line()
	if strings.ContainsAny(line, "\x1b\x07\u202e\n") {
		t.Fatalf("%q", line)
	}
	if !strings.Contains(line, "disabled") || !strings.Contains(line, "lost") {
		t.Fatalf("%q", line)
	}
}

func TestTheDetailFieldsNameWhereTheLoginComesFromButNeverHoldASecret(t *testing.T) {
	cases := []struct {
		name string
		e    entry.Entry
		want string
	}{
		{"secret", entry.Entry{User: "admin", Credential: &entry.Credential{Source: entry.CredSecret, Namespace: "sonarqube", Name: "sonarqube-admin", Key: "pw"}}, "admin, password from sonarqube/sonarqube-admin"},
		{"token", entry.Entry{Credential: &entry.Credential{Source: entry.CredToken, Namespace: "ns", ServiceAccount: "sa"}}, "token from the service account ns/sa"},
		{"command", entry.Entry{User: "u", Credential: &entry.Credential{Source: entry.CredCommand, Command: []string{"pass", "show", "SECRETARG"}}}, "u, password from a command you configured"},
		{"env", entry.Entry{Credential: &entry.Credential{Source: entry.CredEnv, Variable: "DECK_PW"}}, "password from the environment variable DECK_PW"},
		{"none", entry.Entry{User: "u", Credential: &entry.Credential{Source: entry.CredNone}}, "u"},
		{"nothing", entry.Entry{}, ""},
	}
	for _, c := range cases {
		if got := NewRow(c.e, forward.Status{}).Login; got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestTheRowCarriesTheTargetPortsAndAddressItOpens(t *testing.T) {
	e := entry.Entry{Name: "G", Kind: entry.KindForward, Namespace: "mon", Target: "svc/g", RemotePort: "http", Path: "/ui", Hotkey: "g"}
	r := NewRow(e, forward.Status{State: forward.Up, LocalPort: 3000})
	if r.Target != "mon/svc/g" || r.RemotePort != "http" || r.LocalPort != 3000 || r.Opens != "g.localhost:3000/ui" || r.Hotkey != "g" {
		t.Fatalf("%+v", r)
	}
	if idle := NewRow(e, forward.Status{}); !strings.Contains(idle.Opens, "port chosen when opened") {
		t.Fatalf("%q", idle.Opens)
	}
}

func TestALinkACommandAndAHostileEntryHaveTheirOwnDetailFields(t *testing.T) {
	link := NewRow(entry.Entry{Kind: entry.KindURL, URL: "https://x.example"}, forward.Status{})
	if link.Opens != "https://x.example" || link.Target != "" {
		t.Fatalf("%+v", link)
	}
	if NewRow(entry.Entry{Kind: entry.KindCommand, Argv: []string{"a"}}, forward.Status{}).Opens != "" {
		t.Fatal("a command opens no address")
	}
	if bad := NewRow(entry.Entry{Name: "x\x1b[2Jy", Hotkey: "g\x07"}, forward.Status{}); strings.ContainsAny(bad.Name+bad.Hotkey, "\x1b\x07") {
		t.Fatal("sanitized")
	}
}

func TestTheLoginLineShowsTheCatalogHintOnlyWhenNoCredentialIsSet(t *testing.T) {
	e := entry.Entry{Name: "Headlamp", Kind: entry.KindForward, LoginHint: "asks for a service account token"}
	if got := NewRow(e, forward.Status{}).Login; got != "asks for a service account token" {
		t.Fatalf("%q", got)
	}
	e.User = "admin"
	if got := NewRow(e, forward.Status{}).Login; got != "admin, asks for a service account token" {
		t.Fatalf("%q", got)
	}
	e.Credential = &entry.Credential{Source: entry.CredSecret, Namespace: "ns", Name: "s"}
	if got := NewRow(e, forward.Status{}).Login; got != "admin, password from ns/s" {
		t.Fatalf("a set credential replaces the hint: %q", got)
	}
}

func TestARowHoldsEveryTextFieldOnOneLine(t *testing.T) {
	r := NewRow(entry.Entry{Name: "a\nb\tc", Group: "g\nh", Description: "d\r\ne", Kind: entry.KindURL, URL: "https://x.example/\np"}, forward.Status{})
	for _, f := range []string{r.Name, r.Group, r.Description, r.Where, r.Opens} {
		if strings.ContainsAny(f, "\n\r\t") {
			t.Errorf("%q spans lines", f)
		}
	}
	if r.Name != "a b c" {
		t.Errorf("%q", r.Name)
	}
}

func TestAWideTableGetsTheShortFormOfACommandHintAndNoOtherChange(t *testing.T) {
	e := entry.Entry{Name: "Headlamp", Kind: entry.KindForward, User: "admin",
		LoginHint: "asks for a service account token: kubectl create token headlamp -n headlamp --context docker-desktop, or press c to set a token credential"}
	row := NewRow(e, forward.Status{})
	if row.LoginShort != "admin, token: kubectl create token headlamp ..." || !strings.Contains(row.Login, "--context docker-desktop") {
		t.Fatalf("%q | %q", row.LoginShort, row.Login)
	}
	e.LoginHint = "user admin, read the password with kubectl get secret --context c -n ns g -o jsonpath='{.data.p}' | base64 -d"
	if got := NewRow(e, forward.Status{}).LoginShort; got != "admin, password: kubectl get secret ..." {
		t.Fatalf("%q", got)
	}
	e.LoginHint = "creates the admin user on the first visit"
	if got := NewRow(e, forward.Status{}); got.LoginShort != got.Login {
		t.Fatalf("a hint with no command is already short: %q", got.LoginShort)
	}
}

func TestARowCarriesTheBusyPortNoteCleanedAndKeepsItOutOfJSON(t *testing.T) {
	e := entry.Entry{Name: "g", Kind: entry.KindForward, Namespace: "mon", Target: "svc/g", RemotePort: "80"}
	r := NewRow(e, forward.Status{State: forward.Up, LocalPort: 3000, Note: "port 24213 is held by \x1b[31mx"})
	if r.PortNote != "port 24213 is held by [31mx" {
		t.Errorf("%q", r.PortNote)
	}
	data, err := json.Marshal(r)
	if err != nil || strings.Contains(string(data), "24213") {
		t.Errorf("the note is not part of the command output: %s %v", data, err)
	}
	if NewRow(e, forward.Status{}).PortNote != "" {
		t.Error("no status, no note")
	}
}
