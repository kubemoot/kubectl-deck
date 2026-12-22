package weburl

import (
	"errors"
	"testing"
)

func TestValidateAcceptsWebAddresses(t *testing.T) {
	for _, in := range []string{"http://a.example", "https://a.example:8443/x?y=1#z", "http://127.0.0.1:3000/hostname"} {
		if _, err := Validate(in); err != nil {
			t.Errorf("%q: %v", in, err)
		}
	}
}

func TestValidateRefusesWhatAnOpenerCouldMisread(t *testing.T) {
	for _, in := range []string{
		"", "ftp://a.example", "file:///etc/passwd", "javascript:alert(1)", "http://", "https:///x", "a.example",
		"http://a.example/ x", "http://a.example/\tx", "http://a.example/é", "http://a.example/\"x", "http://a.example/'x",
		"http://a.example/<x>", "http://a.example/x\\y", "http://a.example/`x`", "http://a.example/{x}", "http://a.example/|x",
		"http://a.example/^x", "http://a.example/\x1b[2J",
		"http://evil.example.com@127.0.0.1/", "http://user:pass@a.example/", "https://@a.example/", "http://a.example@b.example:80/",
	} {
		if _, err := Validate(in); !errors.Is(err, ErrBadURL) {
			t.Errorf("%q: got %v, want ErrBadURL", in, err)
		}
	}
}

func TestValidPath(t *testing.T) {
	for _, ok := range []string{"/", "/d/home", "/a/b?c=d"} {
		if err := ValidPath(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "@evil.example", ".evil.example", ":8080/x", "//evil.example", "/a b", "/a\x00", "/é", "/a'b", "x/y"} {
		if err := ValidPath(bad); err == nil {
			t.Errorf("%q: want an error", bad)
		}
	}
}
