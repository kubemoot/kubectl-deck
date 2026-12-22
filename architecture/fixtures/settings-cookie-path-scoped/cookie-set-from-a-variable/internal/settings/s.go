package settings

import (
	"net/http"
	"strings"
)

func (s *Server) start() {
	s.srv = &http.Server{Handler: s.secure(s.underPrefix(s.mux))}
}

func (s *Server) redeem(w http.ResponseWriter, id string) {
	http.SetCookie(w, &http.Cookie{Name: s.cookie, Value: id, Path: s.prefix + "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
}

func (s *Server) underPrefix(next http.Handler) http.Handler {
	if !strings.HasPrefix(r.URL.Path, s.prefix) {
		http.NotFound(w, r)
	}
	http.StripPrefix(s.prefix, next).ServeHTTP(w, r)
}

func (s *Server) again(w http.ResponseWriter, c *http.Cookie) {
	http.SetCookie(w, c)
}
