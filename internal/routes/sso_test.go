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
		{"https://team.okta.com/login", "Okta"},
		{"https://dev-1.oktapreview.com/x", "Okta"},
		{"https://sso.example.com/oauth2/v1/authorize?client_id=a", "Okta"},
		{"https://notokta.com/x", ""},
		{"https://login.microsoftonline.com/tenant/oauth2/v2.0/authorize", "Microsoft Entra ID"},
		{"https://accounts.google.com/o/oauth2/v2/auth?client_id=a", "Google"},
		{"https://accounts.google.com.evil.example/x", ""},
		{"https://team.eu.auth0.com/authorize?client_id=a", "Auth0"},
		{"https://auth.example.com/application/o/authorize/?client_id=a", "Authentik"},
		{"https://auth.example.com/if/flow/default-authentication-flow/", "Authentik"},
		{"https://app.example.com/.pomerium/sign_in", "Pomerium"},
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
