package proxy

import "net/http"

func serve(listeners []net.Listener, port int, label string) {
	srv := &http.Server{
		Handler:           http.HandlerFunc(passOn),
		ReadHeaderTimeout: readHeaderTimeout,
	}
	for _, l := range listeners {
		go srv.Serve(l)
	}
}
