package proxy

import "net/http"

func serve(listeners []net.Listener, port int, label string) {
	srv := &http.Server{
		Handler:           newServer(port, label),
		ReadHeaderTimeout: readHeaderTimeout,
	}
	for _, l := range listeners {
		go srv.Serve(l)
		go http.Serve(l, http.HandlerFunc(passOn))
	}
}
