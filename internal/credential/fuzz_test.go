package credential

import (
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

// FuzzParseAnnotationStaysInTheObjectsNamespace holds that no annotation value, however odd, yields a credential in
// another namespace or one of the sources only the person's own file may name, and that parsing never panics.
func FuzzParseAnnotationStaysInTheObjectsNamespace(f *testing.F) {
	for _, s := range []string{"none", "secret:db/password", "token:sa", "secret:other/ns/key", "command:x", "secret:", "token:a/b", "env:X", "\x00", ""} {
		f.Add("team", s)
	}
	f.Fuzz(func(t *testing.T, namespace, value string) {
		c, err := ParseAnnotation(namespace, value)
		if err != nil {
			return
		}
		if c == nil {
			t.Fatal("no credential and no error")
		}
		switch c.Source {
		case entry.CredNone:
		case entry.CredSecret, entry.CredToken:
			if c.Namespace != namespace {
				t.Fatalf("%q put the credential in %q, not the object's %q", value, c.Namespace, namespace)
			}
		default:
			t.Fatalf("%q yielded the source %q, which an annotation may not name", value, c.Source)
		}
	})
}
