package loginproxy

import (
	"net/http"
	"slices"
)

func (p *Proxy) take(value string) *Token {
	i := slices.IndexFunc(p.tokens, func(t *Token) bool { return t.value == value })
	if i < 0 {
		return nil
	}
	t := p.tokens[i]
	p.tokens = slices.Delete(p.tokens, i, i+1)
	return t
}

func (p *Proxy) redeem(w http.ResponseWriter, r *http.Request) {
	t := p.take(r.URL.Query().Get("t"))
	if t == nil && r.URL.Query().Get("t") == "" {
		http.Error(w, refused, http.StatusForbidden)
		return
	}
	value := random()
	p.sessions = append(p.sessions, value)
	http.SetCookie(w, &http.Cookie{Name: p.cookieName(), Value: value, HttpOnly: true, SameSite: http.SameSiteStrictMode})
}

func (p *Proxy) hasSession(r *http.Request) bool {
	c, err := r.Cookie(p.cookieName())
	return err == nil && slices.Contains(p.sessions, c.Value)
}
