package weburl

import (
	"net/url"
	"testing"
)

// FuzzValidateNeverAcceptsMoreThanALink holds that an accepted address is plain http or https with a host and no
// login in it, and that validating an accepted address again changes nothing.
func FuzzValidateNeverAcceptsMoreThanALink(f *testing.F) {
	for _, s := range []string{"http://127.0.0.1:3000/", "https://example.org/a?b=c", "http://a@b/", "javascript:alert(1)", "http://[::1]/", "file:///etc/passwd", "http://x y/", "", "https://h\u202e/"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		got, err := Validate(raw)
		if err != nil {
			return
		}
		u, perr := url.Parse(got)
		if perr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
			t.Fatalf("%q was accepted as %q", raw, got)
		}
		if again, err := Validate(got); err != nil || again != got {
			t.Fatalf("%q is not stable: %q %v", got, again, err)
		}
	})
}
