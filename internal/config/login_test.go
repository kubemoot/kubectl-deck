package config

import (
	"path/filepath"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

func tokenFor(sa string) entry.Credential {
	return entry.Credential{Source: entry.CredToken, Namespace: "headlamp", ServiceAccount: sa}
}

func TestALoginCredentialIsSavedAsAnOverrideForOneContextAndKeepsTheGeneralOnesFields(t *testing.T) {
	st := Store{Path: filepath.Join(t.TempDir(), "settings.json")}
	if err := st.Save(&File{Overrides: []entry.Override{{Name: "Headlamp", Rename: "Lamp"}}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetLoginCredential("Headlamp", "docker-desktop", tokenFor("headlamp")); err != nil {
		t.Fatal(err)
	}
	f, err := st.Load()
	if err != nil || len(f.Overrides) != 2 {
		t.Fatalf("%+v %v", f, err)
	}
	checkScoped(t, f.Overrides)
	if err := st.SetLoginCredential("Headlamp", "docker-desktop", tokenFor("other")); err != nil {
		t.Fatal(err)
	}
	if f, _ = st.Load(); len(f.Overrides) != 2 || f.Overrides[1].Credential.ServiceAccount != "other" {
		t.Fatalf("a second yes for the same context changes that override: %+v", f.Overrides)
	}
}

func TestADeclinedLoginIsRememberedInTheStateForThatEntryAndContextOnly(t *testing.T) {
	st := Store{Path: filepath.Join(t.TempDir(), "settings.json"), StateDir: t.TempDir()}
	if st.LoginDeclined("a", "Headlamp") {
		t.Fatal("nothing declined yet")
	}
	for range 2 {
		if err := st.DeclineLogin("a", "Headlamp"); err != nil {
			t.Fatal(err)
		}
	}
	if !st.LoginDeclined("a", "Headlamp") || st.LoginDeclined("b", "Headlamp") || st.LoginDeclined("a", "Grafana") {
		t.Fatal("per entry and per context")
	}
	if err := (Store{}).DeclineLogin("a", "x"); err == nil {
		t.Fatal("no state folder, no memory: an error, never a silent loss")
	}
}

func checkScoped(t *testing.T, list []entry.Override) {
	t.Helper()
	got := list[1]
	if got.Rename != "Lamp" || len(got.ShowIn) != 1 || got.ShowIn[0] != "docker-desktop" || got.Credential == nil || got.Credential.ServiceAccount != "headlamp" {
		t.Fatalf("%+v", got)
	}
	if list[0].Credential != nil {
		t.Fatal("the general override is untouched")
	}
}
