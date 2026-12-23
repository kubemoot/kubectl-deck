package session

import (
	"context"
	"net/url"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

type answeringPages struct {
	fakePages
	code     int
	location string
}

func (a *answeringPages) Answer(context.Context, string) (int, *url.URL) {
	if a.location == "" {
		return a.code, nil
	}
	u, _ := url.Parse(a.location)
	return a.code, u
}

func TestTheNoLoginLineIsSaidOnlyWhenThePageAsksForALogin(t *testing.T) {
	cases := map[string]struct {
		code     int
		location string
		hint     string
		want     bool
	}{
		"a page":              {code: 200},
		"nothing answered":    {},
		"401":                 {code: 401, want: true},
		"403":                 {code: 403, want: true},
		"login redirect":      {code: 302, location: "/users/sign_in", want: true},
		"sign-in product":     {code: 302, location: "https://x.example/oauth2/start", want: true},
		"other redirect":      {code: 302, location: "/dashboard"},
		"the catalog knows":   {code: 200, hint: "asks for a token: kubectl create token x", want: true},
		"not found, no login": {code: 404},
	}
	for name, c := range cases {
		r := newRig(t)
		r.up(3000)
		r.s.Pages = &answeringPages{code: c.code, location: c.location}
		e := fwdEntry()
		e.Path, e.LoginHint = "/", c.hint
		got, err := r.s.Open(context.Background(), e)
		if err != nil || got.NoLogin != c.want || (got.Hint != "") != c.want {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}

func TestALinkEntryWithNoKnownLoginSaysNothing(t *testing.T) {
	r := newRig(t)
	got, err := r.s.Open(context.Background(), entry.Entry{Name: "x", Kind: entry.KindURL, URL: "https://a.example"})
	if err != nil || got.NoLogin || got.Hint != "" {
		t.Fatalf("%+v %v", got, err)
	}
}
