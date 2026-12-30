package loginproxy

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const (
	siteHeader    = "Sec-Fetch-Site"
	upgradeHeader = "Upgrade"
)

// request sends a request of the method, with the session and the headers given; an empty value sends no header.
func (r *rig) request(method, path string, cookie *http.Cookie, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "http://"+r.host()+path, nil)
	req.AddCookie(cookie)
	for name, value := range headers {
		if value != "" {
			req.Header.Set(name, value)
		}
	}
	w := httptest.NewRecorder()
	r.p.ServeHTTP(w, req)
	return w
}

func TestARequestFromElsewhereIsRefused(t *testing.T) {
	r := newRig(t, "http", fakeLogin{secretValue()})
	cookie := r.session(t)
	own := r.p.URL("")
	origins := []string{"", own, "http://" + label + ".localhost:1", "http://" + label + ".localhost", "https" + strings.TrimPrefix(own, "http"),
		own + ".example", "null"}
	for _, site := range []string{"", "same-origin", "none", "same-site", "cross-site", "other"} {
		for _, origin := range origins {
			r.checkMethods(t, cookie, site, origin)
		}
	}
}

// checkMethods tries every method, plain and as an upgrade, with one pair of headers.
func (r *rig) checkMethods(t *testing.T, cookie *http.Cookie, site, origin string) {
	t.Helper()
	for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodOptions} {
		for _, upgrade := range []string{"", "websocket"} {
			headers := map[string]string{siteHeader: site, originHeader: origin, upgradeHeader: upgrade}
			before := r.up.count()
			got := r.request(method, "/x", cookie, headers)
			passed := r.up.count() > before
			if want := expected(method, site, origin, r.p.URL(""), upgrade); passed != want || (!want && got.Code != http.StatusForbidden) {
				t.Errorf("%s %v: passed %v, code %d", method, headers, passed, got.Code)
			}
		}
	}
}

// expected is the policy written out a second way: who may pass.
func expected(method, site, origin, own, upgrade string) bool {
	switch {
	case site != "":
		return site == "same-origin" || site == "none"
	case origin != "":
		return origin == own
	case upgrade != "":
		return false
	}
	return method == http.MethodGet || method == http.MethodHead
}

func TestTheNavigationFromTheLauncherStillRedeems(t *testing.T) {
	r := newRig(t, "http", fakeLogin{secretValue()})
	_, path := r.mint(t, "/")
	got := r.request(http.MethodGet, path, &http.Cookie{Name: "a", Value: "b"}, map[string]string{siteHeader: "cross-site"})
	if got.Code != http.StatusOK || len(got.Result().Cookies()) != 1 {
		t.Fatalf("%d %v", got.Code, got.Result().Cookies())
	}
}

func TestAClosedListenerMakesNoAddress(t *testing.T) {
	r := newRig(t, "http", fakeLogin{secretValue()})
	r.p.Close()
	if tok, err := r.p.Mint("/"); err == nil || tok != nil {
		t.Fatalf("%v %v", tok, err)
	}
}

func TestANullOriginIsJudgedByFetchMetadataWhenThereIsAny(t *testing.T) {
	r := newRig(t, "http", fakeLogin{secretValue()})
	cookie := r.session(t)
	own := map[string]string{siteHeader: "same-origin", originHeader: "null"}
	if got := r.request(http.MethodPost, "/x", cookie, own); got.Code != http.StatusOK {
		t.Fatalf("a no-referrer page of the dashboard: %d", got.Code)
	}
	if got := r.request(http.MethodPost, "/x", cookie, map[string]string{originHeader: "null"}); got.Code != http.StatusForbidden {
		t.Fatalf("an old browser: %d", got.Code)
	}
}
