package routes

import (
	"net/url"
	"testing"
)

func TestLoginWallNamesTheProductAtTheOtherEndOfARedirect(t *testing.T) {
	for _, c := range []struct{ location, want string }{
		{"https://grafana.example.com/oauth2/start?rd=%2F", "oauth2-proxy"},
		{"https://auth.example.com/oauth2/sign_in", "oauth2-proxy"},
		{"https://dex.example.com/dex/auth?client_id=grafana&state=x", "Dex"},
		{"https://login.example.com/auth?client_id=grafana", "Dex"},
		{"https://sso.example.com/realms/home/protocol/openid-connect/auth", "Keycloak"},
		{"https://authelia.example.com/?rd=https%3A%2F%2Fx", "Authelia"},
		{"https://auth.example.com/?rd=https%3A%2F%2Fx&rm=GET", "Authelia"},
		{"https://team.cloudflareaccess.com/cdn-cgi/access/login/x", "Cloudflare Access"},
		{"https://grafana.example.com/cdn-cgi/access/authorize", "Cloudflare Access"},
		{"https://grafana.example.com/login", ""},
		{"https://login.example.com/auth", ""},
		{"https://example.com/", ""},
		{"/relative/oauth2/", "oauth2-proxy"},
	} {
		u, err := url.Parse(c.location)
		if err != nil {
			t.Fatal(err)
		}
		if got := LoginWall(u); got != c.want {
			t.Errorf("LoginWall(%q) = %q, want %q", c.location, got, c.want)
		}
	}
	if LoginWall(nil) != "" {
		t.Error("no redirect, no wall")
	}
}
