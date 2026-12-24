package proxy

import "net/http"

func serve(listeners []net.Listener, port int, label string) {
	srv := &http.Server{
		Handler:           newServer(port, label),
		ReadHeaderTimeout: readHeaderTimeout,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", passOn)
	mux.Handle("/", srv.Handler)
	srv.Handler = mux
	for _, l := range listeners {
		go srv.Serve(l)
	}
}
