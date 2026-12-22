package config

import (
	"strings"
	"testing"
)

func TestValidateSaysAMixedEntryInWordsAndKeepsTheSchemaDetail(t *testing.T) {
	err := Validate([]byte(`{"entries":[{"name":"a","kind":"url","url":"https://x.example","target":"svc/x"}]}`))
	if err == nil || !strings.Contains(err.Error(), "A url entry cannot also have a Service target; remove one.") || !strings.Contains(err.Error(), "'not' failed") {
		t.Fatalf("%v", err)
	}
}

func TestNormalizeAddressForEachForm(t *testing.T) {
	for in, want := range map[string]string{
		"www.yahoo.com": "https://www.yahoo.com", "host:8443/x": "https://host:8443/x", "10.0.0.5": "http://10.0.0.5",
		"localhost:3000": "http://localhost:3000", "::1": "http://[::1]", "http://a.example": "http://a.example", "  x.example ": "https://x.example", "": "",
	} {
		if got := NormalizeAddress(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	err := Validate([]byte(`{"entries":[{"name":"a","kind":"url","url":"` + NormalizeAddress("user@example.com") + `"}]}`))
	if err == nil {
		t.Fatal("user info is still refused")
	}
}
