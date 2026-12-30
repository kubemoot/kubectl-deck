package menu

import (
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
)

func TestARowSaysHowItsCredentialReachesTheApplication(t *testing.T) {
	cred := &entry.Credential{Source: entry.CredToken, ServiceAccount: "a"}
	for name, tc := range map[string]struct {
		e    entry.Entry
		want string
	}{
		"default":       {entry.Entry{Kind: entry.KindForward, Credential: cred}, "clipboard"},
		"header":        {entry.Entry{Kind: entry.KindForward, Credential: cred, Login: entry.LoginHeader}, "header"},
		"no credential": {entry.Entry{Kind: entry.KindForward, Login: entry.LoginHeader}, ""},
		"a link":        {entry.Entry{Kind: entry.KindURL, Credential: cred, Login: entry.LoginHeader}, ""},
	} {
		if got := NewRow(tc.e, forward.Status{}).LoginMode; got != tc.want {
			t.Errorf("%s: %q", name, got)
		}
	}
}
