package proxy

import (
	"net/http"

	"github.com/kubemoot/kubectl-deck/internal/loopback"
)

type server struct {
	port  int
	label string
}

func newServer(port int, label string) *server {
	return &server{port: port, label: label}
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	prefix, err := s.up.prefix(r.Context())
	if err != nil {
		http.Error(w, noUpstream, http.StatusBadGateway)
		return
	}
	if !loopback.OwnHost(r.Host, s.port, s.label) {
		http.Error(w, refusedHost, http.StatusForbidden)
		return
	}
	s.rp.ServeHTTP(w, r.WithContext(under(r, prefix)))
}
