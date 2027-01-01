package auth

import (
	"context"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/clipboard"
	"github.com/kubemoot/kubectl-deck/internal/credential"
	"github.com/kubemoot/kubectl-deck/internal/entry"
)

// forbiddenBoard is a clipboard that no code may reach.
func forbiddenBoard(t *testing.T) func() (clipboard.Backend, error) {
	t.Helper()
	return func() (clipboard.Backend, error) {
		t.Error("the clipboard was asked for while it is off")
		return nil, clipboard.ErrNoClipboard
	}
}

func offClipboard(t *testing.T) Clipboard {
	return Clipboard{Backend: forbiddenBoard(t), Off: func() bool { return true }}
}

func TestAClipboardThatIsOffCopiesNothingForEveryFormOfLogin(t *testing.T) {
	forms := map[string]entry.Entry{
		"secret":    {User: "admin", Namespace: "mon", Credential: &entry.Credential{Source: entry.CredSecret, Name: "grafana", Key: "p", Namespace: "mon"}},
		"token":     {Credential: &entry.Credential{Source: entry.CredToken, ServiceAccount: "sa", Namespace: "mon"}},
		"command":   {Credential: &entry.Credential{Source: entry.CredCommand, Command: []string{"pass"}}},
		"variable":  {Credential: &entry.Credential{Source: entry.CredEnv, Variable: "PW"}},
		"no user":   {Login: entry.LoginHeader, Credential: &entry.Credential{Source: entry.CredSecret, Name: "s", Key: "k"}},
		"colon":     {Login: entry.LoginHeader, User: "a:b", Credential: &entry.Credential{Source: entry.CredSecret, Name: "s", Key: "k"}},
		"clipboard": {Login: entry.LoginClipboard, Credential: &entry.Credential{Source: entry.CredSecret, Name: "s", Key: "k"}},
	}
	for name, e := range forms {
		res, err := For(e, offClipboard(t)).Prepare(context.Background(), e)
		if err != nil || res.Header != nil || !strings.Contains(res.Hint, NotCopied) || !strings.Contains(res.Hint, e.Credential.From()) {
			t.Errorf("%s: %q %v", name, res.Hint, err)
		}
	}
}

func TestAClipboardThatIsOffNamesTheUserAndTheSource(t *testing.T) {
	e := entry.Entry{User: "admin", Credential: &entry.Credential{Source: entry.CredSecret, Namespace: "mon", Name: "grafana"}}
	res, err := offClipboard(t).Prepare(context.Background(), e)
	if err != nil || res.Hint != NotCopied+"; password from mon/grafana for admin" {
		t.Errorf("%q %v", res.Hint, err)
	}
}

func TestACopyThatReachesPutWhileOffIsStillRefused(t *testing.T) {
	e := entry.Entry{Credential: &entry.Credential{Source: entry.CredEnv, Variable: "PW"}}
	res, err := offClipboard(t).put(context.Background(), e, secretOf(t))
	if err != nil || !strings.HasPrefix(res.Hint, NotCopied) {
		t.Errorf("%q %v", res.Hint, err)
	}
}

func secretOf(t *testing.T) credential.Secret {
	t.Helper()
	return credential.NewSecret(strings.Repeat("s", 8))
}
