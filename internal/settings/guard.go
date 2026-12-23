package settings

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"html"
	"io"
	"net/http"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/loopback"
)

const (
	cookieBase = "deck_session"
	// cookieSuffixBytes is the random part of the cookie name.
	cookieSuffixBytes = 4
	csrfField         = "csrf"
	csrfHeader        = "X-CSRF-Token"
	maxBody           = 1 << 20

	// csp is the content security policy of every response: nothing but the server's own files, no inline script or
	// style, no framing, forms that post only to this server.
	csp = "default-src 'self'; script-src 'self'; style-src 'self'; frame-ancestors 'none'; form-action 'self'; base-uri 'none'"
)

type sessionKey struct{}

// secure sets the security headers on every response, including the refusals, and sends no CORS header.
func (s *Server) secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

// handle registers a route behind the guard. It is the only way a route is registered: a check in the architecture
// tests fails the build if any other call registers one.
func (s *Server) handle(pattern string, h http.HandlerFunc) {
	s.mux.Handle(pattern, s.guard(h))
}

// handleEntry registers the one route that has no session yet: the address with the one-time token. It still checks
// the Host header, and it hands the session out.
func (s *Server) handleEntry(pattern string, h http.HandlerFunc) {
	s.mux.Handle(pattern, s.hostGuard(h))
}

// hostOK accepts exactly 127.0.0.1:<port>, which stops a page on another name (DNS rebinding) from reaching the server
// through the browser. localhost is refused: it is the host of the forwarded applications, and the settings cookie must
// never share a cookie host with them.
func (s *Server) hostOK(host string) bool {
	s.mu.Lock()
	port := s.port
	s.mu.Unlock()
	return port > 0 && loopback.HostIn(host, port, loopback.HostV4)
}

func (s *Server) hostGuard(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.hostOK(r.Host) {
			s.refuse(w, refusedForeign, "the Host header is not this server's own address")
			return
		}
		h(w, r)
	})
}

// guard is the check every other route passes: the Host header, a valid session cookie, and for anything that can
// change state an Origin equal to the page's own origin and the session's CSRF token.
func (s *Server) guard(h http.HandlerFunc) http.Handler {
	return s.hostGuard(func(w http.ResponseWriter, r *http.Request) {
		sess := s.sessionFor(r)
		if sess == nil {
			s.refuse(w, refusedClosed, "no session: open the page from deck")
			return
		}
		s.touch() // only a request with a valid session counts as use, so a stray request cannot keep the server alive
		if unsafeMethod(r.Method) {
			if why := s.postProblem(r, sess); why != "" {
				s.refuse(w, refusedForeign, why)
				return
			}
		}
		h(w, r.WithContext(context.WithValue(r.Context(), sessionKey{}, sess)))
	})
}

func unsafeMethod(m string) bool { return m != http.MethodGet && m != http.MethodHead }

// postProblem returns why a state-changing request is refused, or "".
func (s *Server) postProblem(r *http.Request, sess *session) string {
	if r.Header.Get("Origin") != "http://"+r.Host {
		return "the Origin header is missing or is not this page's own"
	}
	r.Body = http.MaxBytesReader(nil, r.Body, maxBody)
	token := r.Header.Get(csrfHeader)
	if token == "" {
		token = r.PostFormValue(csrfField)
	}
	if subtle.ConstantTimeCompare([]byte(token), []byte(sess.csrf)) != 1 {
		return "the CSRF token is missing or wrong"
	}
	return ""
}

// What a refusal tells the person: the page has closed, or the request was not the page's own. The technical reason goes
// to deck's terminal (Options.Refused), never to the browser.
const (
	refusedClosed  = "This settings page has closed. Open it again from deck with s or kubectl deck settings."
	refusedForeign = "This request did not come from the settings page, so deck refused it."
)

// refuseStyle is the one style block of the refusal page. The refusal response allows exactly this block in its CSP by
// its hash (refuseCSP), with no unsafe-inline, so no route and no stylesheet is needed for a page whose reader has no
// session.
const refuseStyle = `body{font-family:system-ui,sans-serif;max-width:36rem;margin:4rem auto;padding:0 1rem;line-height:1.5}` +
	`h1{font-size:1.2rem}p{border-left:4px solid #b3261e;padding:.5rem 1rem}@media (prefers-color-scheme:dark){body{background:#1b1b1b;color:#eee}}`

// refuseCSP is the page's content security policy with the hash of refuseStyle in place of 'self' for styles.
func refuseCSP() string {
	sum := sha256.Sum256([]byte(refuseStyle))
	return strings.Replace(csp, "style-src 'self'", "style-src 'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'", 1)
}

// refuseTemplate is the page of a refusal: semantic HTML and the one hashed style block, no script and no stylesheet
// route (a route that skips the session cookie is allowed only for the one-time address, settings-server-guarded).
const refuseTemplate = `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>kubectl deck settings</title>
<meta name="viewport" content="width=device-width, initial-scale=1"><meta name="color-scheme" content="light dark">
<style>` + refuseStyle + `</style></head><body><main><h1>kubectl deck settings</h1><p role="alert">%s</p></main></body></html>`

// refuse answers 403 with a friendly page and tells the terminal why.
func (s *Server) refuse(w http.ResponseWriter, friendly, why string) {
	if s.opts.Refused != nil {
		s.opts.Refused(why)
	}
	w.Header().Set("Content-Security-Policy", refuseCSP())
	w.Header().Set(headerContentType, contentTypeHTML)
	w.WriteHeader(http.StatusForbidden)
	_, _ = fmt.Fprintf(w, refuseTemplate, html.EscapeString(friendly))
}

// sessionFor finds the session the request's cookie names.
func (s *Server) sessionFor(r *http.Request) *session {
	c, err := r.Cookie(s.cookie)
	if err != nil || c.Value == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[c.Value]
}

// redeem swaps the one-time token for a session cookie. The token works once.
func (s *Server) redeem(w http.ResponseWriter, r *http.Request) {
	sum := sha256.Sum256([]byte(r.PathValue("token")))
	s.mu.Lock()
	tok := s.tokens[sum]
	delete(s.tokens, sum)
	s.mu.Unlock()
	if tok == nil {
		s.refuse(w, refusedClosed, "this address was already used or is not one deck made")
		return
	}
	tok.done()
	s.touch()
	id, err := randomToken()
	csrf, err2 := randomToken()
	if err != nil || err2 != nil {
		http.Error(w, "no randomness", http.StatusInternalServerError)
		return
	}
	s.mu.Lock()
	if len(s.sessions) >= maxSessions {
		s.dropOldestSession()
	}
	s.seq++
	s.sessions[id] = &session{csrf: csrf, born: s.seq}
	s.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: s.cookie, Value: id, Path: s.prefix + "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	// Not a redirect: the address was opened from a file:// launcher page, a cross-site initiator, and a browser sends
	// no SameSite=Strict cookie on a navigation that starts there or on the redirects that follow it. This page sets the
	// cookie and then moves on by itself, so the next navigation starts from this origin and carries the cookie.
	w.Header().Set(headerContentType, contentTypeHTML)
	_, _ = io.WriteString(w, strings.ReplaceAll(continuePage, "%PREFIX%/", html.EscapeString(s.prefix+tok.landingOrRoot())))
}

// dropOldestSession forgets the session made first; the caller holds s.mu. The others keep working.
func (s *Server) dropOldestSession() {
	oldest, found := "", false
	for id, sess := range s.sessions {
		if !found || sess.born < s.sessions[oldest].born {
			oldest, found = id, true
		}
	}
	delete(s.sessions, oldest)
}

// continuePage holds no script, so the content security policy stands: a meta refresh to the page, and a link for a
// browser that does not follow it.
const continuePage = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta http-equiv="refresh" content="0;url=%PREFIX%/"><title>deck settings</title></head>
<body><p><a href="%PREFIX%/">Continue to settings</a></p></body></html>
`

func sessionOf(r *http.Request) *session {
	sess, _ := r.Context().Value(sessionKey{}).(*session)
	return sess
}

// landingOrRoot is the path after the prefix the redeemed address leads to.
func (t *token) landingOrRoot() string {
	if t.landing == "" {
		return "/"
	}
	return t.landing
}
