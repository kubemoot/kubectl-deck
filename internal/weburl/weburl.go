// Package weburl is the one rule for an address deck opens and for the path it adds to a host. Discovery applies it
// when it reads an annotation and the browser applies it again before it starts an opener, so what the browser would
// refuse never reaches the menu as an openable entry.
package weburl

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// ErrBadURL means the address is not one deck opens.
var ErrBadURL = errors.New("only http and https addresses are opened")

// forbidden are characters that no address deck opens contains; refusing them keeps the address one
// argument on every platform's opener.
const forbidden = " \"'<>\\^`{}|"

const (
	firstPrintable = 0x21
	lastPrintable  = 0x7e
)

// plain reports whether s holds only printable ASCII and none of the forbidden characters.
func plain(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r < firstPrintable || r > lastPrintable }) < 0 &&
		!strings.ContainsAny(s, forbidden)
}

// Validate returns the address if it is an http or https address with a host and nothing a
// platform's opener could read as more than a link.
func Validate(raw string) (string, error) {
	if raw == "" || !plain(raw) {
		return "", fmt.Errorf("%w: it is empty or has spaces, control, non-ASCII or other characters an opener could misread", ErrBadURL)
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "", ErrBadURL
	}
	if u.User != nil || strings.Contains(u.Host, "@") {
		// http://evil.example.com@127.0.0.1/ reads as the loopback to a person and as evil.example.com to a skimmer; a
		// login in an address would also sit in the opener's command line.
		return "", fmt.Errorf("%w: an address with a user name or password in it is refused", ErrBadURL)
	}
	return u.String(), nil
}

// ValidPath reports whether p can be added after a host: it starts with a slash, so it cannot turn the host into
// something else (a path of "@evil.example" would), and it holds only characters an address may hold.
func ValidPath(p string) error {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || !plain(p) {
		return errors.New("a path must start with a single / and hold no spaces, control or non-ASCII characters")
	}
	return nil
}
