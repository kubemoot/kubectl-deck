package config

import (
	"net"
	"regexp"
	"strings"
)

// schemeStart matches a scheme at the start of an address, such as https://; "://" later in the text (a query) is not one.
var schemeStart = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*://`)

// NormalizeAddress adds the scheme a person left off an address typed in a form: https://, and http:// for localhost
// and any IP address, which rarely serve TLS. An address that has a scheme is returned as typed (trimmed). Only forms
// and hints use it: the settings file is read strictly and never rewritten this way, and the result is validated like
// any other address, so a user name or password in it is still refused.
func NormalizeAddress(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || schemeStart.MatchString(s) {
		return s
	}
	if plainHost(s) {
		return "http://" + bracketed(s)
	}
	return "https://" + s
}

// plainHost says the address names localhost or an IP address.
func plainHost(s string) bool {
	host := s
	if i := strings.IndexAny(host, "/?#"); i >= 0 {
		host = host[:i]
	}
	if i := strings.LastIndex(host, "@"); i >= 0 {
		host = host[i+1:]
	}
	if net.ParseIP(host) != nil {
		return true // a bare IPv4 or IPv6 address, with no port
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	return strings.EqualFold(host, "localhost") || net.ParseIP(host) != nil
}

// bracketed puts a bare IPv6 address in the brackets a URL needs.
func bracketed(s string) string {
	if ip := net.ParseIP(s); ip != nil && ip.To4() == nil && !strings.HasPrefix(s, "[") {
		return "[" + s + "]"
	}
	return s
}
