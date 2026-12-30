package proxy

import (
	"net/http"
	"testing"
)

func TestOwnLocationIsWrittenOnTheGivenHostAndOthersAreKept(t *testing.T) {
	for loc, want := range map[string]string{
		"https://localhost:9/a": "http://g.localhost:1/a",
		"http://other:9/a":      "http://other:9/a",
		"/a":                    "/a",
		"":                      "",
	} {
		h := http.Header{}
		if loc != "" {
			h.Set("Location", loc)
		}
		RewriteOwnLocation(h, 9, "g.localhost:1")
		if h.Get("Location") != want {
			t.Errorf("%q: %q", loc, h.Get("Location"))
		}
	}
}
