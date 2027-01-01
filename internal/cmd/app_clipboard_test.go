package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/auth"
	"github.com/kubemoot/kubectl-deck/internal/clipboard"
	"github.com/kubemoot/kubectl-deck/internal/cluster"
	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/entry"
)

// loginFromVariable is an entry whose login is read without a cluster, so only the clipboard is in play.
var loginFromVariable = entry.Entry{Name: "app", Kind: entry.KindForward, Credential: &entry.Credential{Source: entry.CredEnv, Variable: "DECK_TEST_LOGIN"}}

// appWithForbiddenClipboard is an app whose clipboard fails the test when anything asks for it.
func appWithForbiddenClipboard(t *testing.T, getenv func(string) string) *app {
	t.Helper()
	a := newApp()
	a.getenv = getenv
	a.detectClipboard = func() (clipboard.Backend, error) {
		t.Error("the clipboard was asked for while it is off")
		return nil, clipboard.ErrNoClipboard
	}
	return a
}

func authHint(t *testing.T, a *app, settings string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	pick := a.authFor(&cluster.Pinned{}, config.Store{Path: path, Warn: os.Stderr})
	res, err := pick(loginFromVariable).Prepare(context.Background(), loginFromVariable)
	if err != nil {
		t.Fatal(err)
	}
	return res.Hint
}

func TestNoLoginReachesTheClipboardWhenTheSettingOrTheVariableTurnsItOff(t *testing.T) {
	none := func(string) string { return "" }
	set := func(k string) string {
		if k == config.EnvNoClipboard {
			return "1"
		}
		return ""
	}
	for name, c := range map[string]struct {
		getenv   func(string) string
		settings string
	}{
		"setting":       {none, `{"settings":{"clipboard":false}}`},
		"variable":      {set, `{}`},
		"variable wins": {set, `{"settings":{"clipboard":true}}`},
		"broken file":   {none, `{not json`},
	} {
		hint := authHint(t, appWithForbiddenClipboard(t, c.getenv), c.settings)
		if !strings.HasPrefix(hint, auth.NotCopied) {
			t.Errorf("%s: %q", name, hint)
		}
	}
}
