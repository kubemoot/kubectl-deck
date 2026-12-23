package session

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/routes"
)

// answerer is a page checker that says what a page answered and where it redirects.
type answerer interface {
	Answer(ctx context.Context, address string) (int, *url.URL)
}

// loginWords are the path parts of an address that is a login form.
var loginWords = []string{"login", "signin", "sign_in", "sign-in"}

// asksLogin says whether the person has something to sign in to: the catalog knows how the application signs in, or its
// page answers 401 or 403, or sends to a login.
func (s *Session) asksLogin(ctx context.Context, e entry.Entry, link string) bool {
	if e.LoginHint != "" {
		return true
	}
	a, ok := s.Pages.(answerer)
	if !ok {
		return false
	}
	code, to := a.Answer(ctx, link)
	if code == http.StatusUnauthorized || code == http.StatusForbidden {
		return true
	}
	return to != nil && (routes.LoginWall(to) != "" || isLoginPath(to.Path))
}

func isLoginPath(path string) bool {
	path = strings.ToLower(path)
	for _, word := range loginWords {
		if strings.Contains(path, word) {
			return true
		}
	}
	return false
}
