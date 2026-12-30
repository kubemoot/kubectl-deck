package loginproxy

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"html"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const (
	secretBytes = 32 // 256 bits
	// maxHeld bounds the sessions and the unused one-time addresses kept; the oldest goes first.
	maxHeld = 16
)

// errClosed refuses an address for a listener that has ended, which nothing would ever redeem or remove.
var errClosed = errors.New("the header login has ended")

type digest = [sha256.Size]byte

// Token is one one-time address.
type Token struct {
	// Address is http://<label>.localhost:<port>/.deck/session?t=<random>.
	Address string
	hash    digest
	landing string

	mu      sync.Mutex
	release func()
	done    bool
}

// SetRelease stores what removes whatever carried the address to the browser; it runs once, when the address is redeemed
// or dropped or the listener closes, and at once when one of those already happened.
func (t *Token) SetRelease(release func()) {
	if release == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.done {
		release()
		return
	}
	t.release = release
}

func (t *Token) finish() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.done = true
	if t.release != nil {
		t.release()
		t.release = nil
	}
}

func random() (string, error) {
	b := make([]byte, secretBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Mint makes a one-time address that leads to landing, a path of the application with its query.
func (p *Proxy) Mint(landing string) (*Token, error) {
	value, err := random()
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(landing, "/") || strings.HasPrefix(landing, "//") {
		landing = "/"
	}
	t := &Token{Address: p.URL(sessionPath + "?" + tokenParam + "=" + value), hash: sha256.Sum256([]byte(value)), landing: landing}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, errClosed
	}
	var dropped *Token
	if len(p.tokens) >= maxHeld {
		dropped, p.tokens = p.tokens[0], p.tokens[1:]
	}
	p.tokens = append(p.tokens, t)
	p.mu.Unlock()
	if dropped != nil {
		dropped.finish()
	}
	return t, nil
}

// take removes and returns the token with the value, so that it is good once.
func (p *Proxy) take(value string) *Token {
	sum := sha256.Sum256([]byte(value))
	p.mu.Lock()
	defer p.mu.Unlock()
	i := slices.IndexFunc(p.tokens, func(t *Token) bool { return t.hash == sum })
	if i < 0 {
		return nil
	}
	t := p.tokens[i]
	p.tokens = slices.Delete(p.tokens, i, i+1)
	return t
}

// redeem gives the browser that holds an unused one-time address its session cookie, and sends it on to the page. The page
// is a meta refresh and not a redirect: a browser that came from the launcher file withholds a SameSite=Strict cookie
// from a redirect, and not from the navigation the page starts.
func (p *Proxy) redeem(w http.ResponseWriter, r *http.Request) {
	t := p.take(r.URL.Query().Get(tokenParam))
	if t == nil {
		http.Error(w, refusedSession, http.StatusForbidden)
		return
	}
	defer t.finish()
	value, err := random()
	if err != nil {
		http.Error(w, internalFail, http.StatusInternalServerError)
		return
	}
	p.mu.Lock()
	if len(p.sessions) >= maxHeld {
		p.sessions = p.sessions[1:]
	}
	p.sessions = append(p.sessions, sha256.Sum256([]byte(value)))
	p.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: p.cookieName(), Value: value, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	to := html.EscapeString(t.landing)
	_, _ = w.Write([]byte("<!doctype html>\n<meta charset=\"utf-8\">\n<title>kubectl deck</title>\n" +
		"<meta http-equiv=\"refresh\" content=\"0;url=" + to + "\">\n<p><a href=\"" + to + "\">Continue</a></p>\n"))
}

func (p *Proxy) cookieName() string { return cookiePrefix + strconv.Itoa(p.port) }

// hasSession says whether the request carries the cookie of a session this listener gave.
func (p *Proxy) hasSession(r *http.Request) bool {
	for _, c := range r.CookiesNamed(p.cookieName()) {
		sum := sha256.Sum256([]byte(c.Value))
		p.mu.Lock()
		ok := slices.Contains(p.sessions, sum)
		p.mu.Unlock()
		if ok {
			return true
		}
	}
	return false
}
