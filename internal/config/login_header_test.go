package config

import (
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

func TestAnOverrideSetsHowTheLoginIsSent(t *testing.T) {
	d := entry.Entry{Name: "g", Kind: entry.KindForward, Namespace: "n", Target: "svc/g", RemotePort: "80"}
	if got := applyOverride(d, entry.Override{Name: "g", Login: entry.LoginHeader}); got.Login != entry.LoginHeader {
		t.Fatalf("%+v", got)
	}
	d.Login = entry.LoginHeader
	if got := applyOverride(d, entry.Override{Name: "g"}); got.Login != entry.LoginHeader {
		t.Fatal("an override that says nothing changed the login")
	}
}
