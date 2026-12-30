package cmd

import (
	"os"
	"strings"
	"testing"
)

// The help of --login and docs/usage.md list the same cases where the credential is copied instead of sent.
func TestTheHelpAndTheDocsListEveryCaseWhereALoginIsCopied(t *testing.T) {
	docs, err := os.ReadFile("../../docs/usage.md")
	if err != nil {
		t.Fatal(err)
	}
	flat := func(s string) string { return strings.Join(strings.Fields(strings.ReplaceAll(s, "`", "")), " ") }
	_, list, _ := strings.Cut(string(docs), "deck copies the credential instead, and says why, when a")
	list, _, _ = strings.Cut(list, "A header login always")
	help := flat(newApp().openCmd().Long)
	for _, c := range []struct{ help, docs string }{
		{"a password with no user", "a password with no user"},
		{"a user with a colon", "a user with a colon"},
		{"a token with a space or a character outside plain ASCII", "a token with a space or a character outside plain ASCII"},
		{"a link", "a link entry"},
		{"a forward another terminal runs", "a forward that another terminal runs"},
		{"the service proxy", "the service proxy"},
		{"an entry on plain localhost", "an entry that opens on plain localhost"},
		{"waiting for its first use (up or --no-browser)", "still waits for it, under up or --no-browser"},
		{"a login proxy that cannot start", "a local proxy that cannot start"},
	} {
		if !strings.Contains(help, c.help) || !strings.Contains(flat(list), c.docs) {
			t.Errorf("help %q or docs %q is missing", c.help, c.docs)
		}
	}
}
