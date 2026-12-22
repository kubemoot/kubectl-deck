package readmeblock

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReplaceKeepsTheTextAroundTheMarkers(t *testing.T) {
	in := "a\n<!-- BEGIN x -->\nold\n<!-- END x -->\nb\n"
	got, err := Replace(in, "x", "new\n")
	if err != nil || got != "a\n<!-- BEGIN x -->\nnew\n<!-- END x -->\nb\n" {
		t.Fatalf("%q %v", got, err)
	}
	if again, _ := Replace(got, "x", "new"); again != got {
		t.Fatal("replacing twice changes nothing")
	}
}

func TestReplaceRefusesMissingOrReversedMarkers(t *testing.T) {
	for _, in := range []string{"nothing", "<!-- END x -->\n<!-- BEGIN x -->"} {
		if _, err := Replace(in, "x", "b"); err == nil {
			t.Errorf("%q is refused", in)
		}
	}
}

func TestCheckFailsOnADifferenceAndRewritesOnlyWhenAsked(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.md")
	if err := os.WriteFile(path, []byte("<!-- BEGIN x -->\nold\n<!-- END x -->\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Check(path, "x", "new", os.WriteFile); err == nil || !strings.Contains(err.Error(), Update) {
		t.Fatalf("%v", err)
	}
	t.Setenv(Update, "1")
	if err := Check(path, "x", "new", os.WriteFile); err != nil {
		t.Fatal(err)
	}
	t.Setenv(Update, "")
	if err := Check(path, "x", "new", os.WriteFile); err != nil {
		t.Fatalf("after the rewrite it matches: %v", err)
	}
	if err := Check(filepath.Join(t.TempDir(), "none.md"), "x", "y", os.WriteFile); err == nil {
		t.Fatal("a missing file is an error")
	}
}
