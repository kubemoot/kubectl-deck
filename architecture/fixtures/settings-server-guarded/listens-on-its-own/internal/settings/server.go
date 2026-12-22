package settings

import (
	"net/http"

	"github.com/kubemoot/kubectl-deck/internal/loopback"
)

func (s *Server) start() {
	s.srv = &http.Server{Handler: s.secure(s.underPrefix(s.mux))}
	s.ln = loopback.ListenFree()
}

func (s *Server) routes() {
	s.handle("GET /pages", s.pages)
	s.handleEntry("GET /s/{token}", s.redeem)
}

func (s *Server) handle(pattern string, h http.HandlerFunc) {
	s.mux.Handle(pattern, s.guard(h))
}

func (s *Server) handleEntry(pattern string, h http.HandlerFunc) {
	s.mux.Handle(pattern, s.hostGuard(h))
}

func (s *Server) guard(h http.Handler) http.Handler {
	s.hostGuard(h)
	sessionFor(r)
	postProblem(r)
}

func (s *Server) hostGuard(h http.Handler) http.Handler {
	hostOK(r)
}

func (s *Server) other() {
	http.ListenAndServe("x", nil)
}
