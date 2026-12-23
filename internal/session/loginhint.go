package session

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/pagecheck"
	"github.com/kubemoot/kubectl-deck/internal/routes"
)

// loginWords are the path parts of an address that is a login form.
var loginWords = []string{"login", "signin", "sign_in", "sign-in"}

// afterOpen looks once at the page the browser was given: whether it asks for the missing login, and whether it is
// there. The catalog can say the application signs in, and then nothing is asked for that.
func (s *Session) afterOpen(ctx context.Context, e entry.Entry, link string, out *Opened, ungated bool) {
	needLogin := out.NoLogin && e.LoginHint == ""
	// A forward another terminal started is not checked for its path: the person did not just open it.
	needPath := e.Kind == entry.KindForward && !out.Reused && ungated
	code, to := s.answerOf(ctx, link, needLogin || needPath)
	if needLogin && !asksLogin(code, to) {
		out.dropNoLogin()
	}
	if needPath && code == http.StatusNotFound {
		out.PageNote = pagecheck.NotFoundNote
	}
}

// answerOf makes the one request, once the forward is up: no retries, so a slow application is not mistaken for a
// wrong path. Nothing is sent when nothing is to be learned or no checker is set.
func (s *Session) answerOf(ctx context.Context, link string, wanted bool) (int, *url.URL) {
	if !wanted || s.Pages == nil {
		return 0, nil
	}
	return s.Pages.Answer(ctx, link)
}

// asksLogin says whether a page answers 401 or 403, or sends to a login.
func asksLogin(code int, to *url.URL) bool {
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
