package proxy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// probeTimeout is a safety net for the one look at the proxied port before the listener opens; the API server answers
// at once or says why it cannot.
const probeTimeout = 15 * time.Second

// maxStatusBody is the most of an answer read to tell the API server's own Status from a page.
const maxStatusBody = 4096

// apiStatus is the part of a Kubernetes Status object the look reads.
type apiStatus struct {
	Kind    string `json:"kind"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

// NotHTTPError says the API server could not get an HTTP answer from the port: what listens there speaks another
// protocol, or nothing is listening. The service proxy carries only HTTP and HTTPS.
type NotHTTPError struct {
	Object, Port, Said string
}

func (e *NotHTTPError) Error() string {
	return fmt.Sprintf("port %s of %s did not answer HTTP through the service proxy, which carries only HTTP and HTTPS ports; use --via forward to reach another protocol (the API server said: %s)", e.Port, e.Object, e.Said)
}

// RefusedError says the API server refused this account the proxy: it lacks get on services/proxy (or pods/proxy).
type RefusedError struct{ Said string }

func (e *RefusedError) Error() string {
	return "the API server refused the service proxy: " + e.Said
}

// NoPodError says the Service has no Ready pod behind it, so the proxy has nowhere to send a request.
type NoPodError struct{ Object string }

func (e *NoPodError) Error() string { return e.Object + " has no Ready pod to serve the page yet" }

// look asks the API server's proxy for the object's root once and reads what it says about reaching the port. A page of
// any status passes: a 404 or a login redirect is the application answering. Only the API server's own Status refusing
// the account, or failing to reach the port, is an error.
func look(ctx context.Context, rt http.RoundTripper, base *url.URL, prefix, object, port string) error {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	target := *base
	target.Path = strings.TrimSuffix(base.Path, "/") + prefix + "/"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), http.NoBody)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "*/*")
	req.Header.Set("User-Agent", "kubectl-deck")
	resp, err := rt.RoundTrip(req)
	if err != nil {
		return fmt.Errorf("the Kubernetes API server did not answer the service proxy: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	return judge(resp, object, port)
}

// judge reads the API server's answer to the look.
func judge(resp *http.Response, object, port string) error {
	if resp.StatusCode < http.StatusBadRequest {
		return nil
	}
	var st apiStatus
	if json.NewDecoder(io.LimitReader(resp.Body, maxStatusBody)).Decode(&st) != nil || st.Kind != "Status" {
		return nil
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return &RefusedError{Said: st.Message}
	case strings.Contains(st.Message, "no endpoints available"):
		return &NoPodError{Object: object}
	case resp.StatusCode >= http.StatusBadGateway && resp.StatusCode <= http.StatusGatewayTimeout:
		return &NotHTTPError{Object: object, Port: port, Said: short(st.Message)}
	}
	return nil
}

// maxSaid is the most of the API server's words kept in a message: a service that is not HTTP may have sent a banner.
const maxSaid = 160

// short cuts the API server's words to one line of at most maxSaid characters.
func short(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	if r := []rune(s); len(r) > maxSaid {
		return string(r[:maxSaid]) + "..."
	}
	return s
}

// IsRefused says whether the error is the API server refusing the account the proxy.
func IsRefused(err error) bool {
	var r *RefusedError
	return errors.As(err, &r)
}
