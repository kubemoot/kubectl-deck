package cmd

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/auth"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/resource"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

const loginFlag = "--login"

// loginRecorder records the login setting of each entry whose login is prepared.
type loginRecorder struct{ seen []string }

func (l *loginRecorder) Prepare(_ context.Context, e entry.Entry) (auth.Result, error) {
	l.seen = append(l.seen, e.Login)
	return auth.Result{Hint: "password copied"}, nil
}

func loginHarness(t *testing.T, login string) (*harness, *loginRecorder) {
	t.Helper()
	e := entry.Entry{Name: "Grafana", Kind: entry.KindForward, Namespace: "mon", Target: "svc/grafana", RemotePort: "http", Login: login,
		Credential: &entry.Credential{Source: entry.CredEnv, Variable: "X"}, Source: entry.SourceFile, Cluster: fakeIdentity}
	h := newHarness(t, e)
	rec := &loginRecorder{}
	h.app.newSession = h.sessionWith(h.app.newSession, func(s *session.Session) {
		s.Auth = func(entry.Entry) auth.Authenticator { return rec }
	})
	return h, rec
}

func TestTheLoginFlagOverridesTheEntrysSettingForOneOpen(t *testing.T) {
	for _, tc := range []struct{ setting, flag, want string }{
		{"", "", ""},
		{"", entry.LoginHeader, entry.LoginHeader},
		{entry.LoginHeader, entry.LoginClipboard, entry.LoginClipboard},
		{entry.LoginHeader, "", entry.LoginHeader},
	} {
		h, rec := loginHarness(t, tc.setting)
		args := []string{"grafana"}
		if tc.flag != "" {
			args = append(args, loginFlag, tc.flag)
		}
		if err := openUntilBrowser(t, h, args...); err != nil {
			t.Fatal(err)
		}
		if len(rec.seen) != 1 || rec.seen[0] != tc.want {
			t.Errorf("%+v: prepared %q", tc, rec.seen)
		}
	}
}

func TestAnUnknownLoginIsRefusedBeforeAnythingStarts(t *testing.T) {
	for _, bad := range []string{"basic", "Header", " header"} {
		h, rec := loginHarness(t, "")
		err := h.app.newSessionRefuses(t, h, bad)
		if err == nil || !strings.Contains(err.Error(), "--login is clipboard or header") || len(rec.seen) != 0 {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func (a *app) newSessionRefuses(t *testing.T, h *harness, login string) error {
	t.Helper()
	a.newSession = func(context.Context, io.Writer) (*session.Session, error) {
		t.Fatal("a session was built")
		return nil, nil
	}
	return h.run(t, openVerb, "grafana", loginFlag, login)
}

func TestTheLoginFlagReachesTheCandidatePortsToo(t *testing.T) {
	a := newApp()
	plan := openPlan{choices: &resource.Plan{}}
	a.applyLogin(&plan)
	if plan.e.Login != "" || plan.choices.Entry.Login != "" {
		t.Fatalf("%+v", plan)
	}
	a.login = entry.LoginHeader
	a.applyLogin(&plan)
	if plan.e.Login != entry.LoginHeader || plan.choices.Entry.Login != entry.LoginHeader {
		t.Fatalf("%+v", plan)
	}
}

func TestAHeaderLoginIsNeverReplacedByAPublicRoute(t *testing.T) {
	a := newApp()
	cred := &entry.Credential{Source: entry.CredToken}
	if a.forwardAsked(entry.Entry{Credential: cred}) {
		t.Fatal("a plain entry may open a route")
	}
	if !a.forwardAsked(entry.Entry{Credential: cred, Login: entry.LoginHeader}) {
		t.Fatal("a header login needs deck's own forward")
	}
	c := &controller{}
	got, words := c.routeOrForward(entry.Entry{Name: "x", Credential: cred, Login: entry.LoginHeader}, false)
	if got.Name != "x" || words != "" {
		t.Fatalf("%+v %q", got, words)
	}
}
