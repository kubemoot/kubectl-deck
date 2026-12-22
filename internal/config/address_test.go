package config

import "testing"

func TestASchemeCountsOnlyAtTheStartOfTheAddress(t *testing.T) {
	for in, want := range map[string]string{
		"a.com/?u=://x": "https://a.com/?u=://x",
		"HTTP://a.com":  "HTTP://a.com",
		"git+ssh://h/p": "git+ssh://h/p",
		"://x":          "https://://x",
	} {
		if got := NormalizeAddress(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
