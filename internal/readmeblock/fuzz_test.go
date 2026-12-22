package readmeblock

import (
	"strings"
	"testing"
)

// FuzzReplaceKeepsEverythingOutsideTheMarkers holds that a replaced block changes only what lies between its markers,
// and that replacing with the same body again changes nothing.
func FuzzReplaceKeepsEverythingOutsideTheMarkers(f *testing.F) {
	f.Add("a\n<!-- BEGIN x -->\nold\n<!-- END x -->\nb\n", "x", "new\n")
	f.Add("<!-- END x --><!-- BEGIN x -->", "x", "")
	f.Add("", "", "")
	f.Fuzz(func(t *testing.T, text, name, body string) {
		got, err := Replace(text, name, body)
		if err != nil {
			return
		}
		begin, end := markers(name)
		i, j := strings.Index(text, begin), strings.Index(text, end)
		if !strings.HasPrefix(got, text[:i+len(begin)]) || !strings.HasSuffix(got, text[j:]) {
			t.Fatalf("text outside the markers changed: %q", got)
		}
		if again, err := Replace(got, name, body); err != nil || again != got {
			t.Fatalf("a second replace changed the text: %q %v", again, err)
		}
	})
}
