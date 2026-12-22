// Package architecture holds the one architecture test that is a Go test and not an ADL rule: the tests of a package
// that resolves a folder under the home or temp folder isolate themselves, so a test run never writes the real
// ~/.config/kubectl-deck. The ADL rules are in architecture/adl/ and their fitness functions in architecture/fitness/.
package architecture

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

const repoRoot = "../.."

// homeResolvers are calls that find a folder under the person's home or the shared temp folder. A package whose code
// makes one, and the packages that reach them (cmd and session), must isolate their tests with testenv.Run, so a test
// run never writes the real ~/.config/kubectl-deck.
var homeResolvers = []string{"os.UserConfigDir", "os.UserHomeDir", "os.TempDir", "XDG_"}

var isolatedAlways = map[string]bool{"internal/cmd": true, "internal/session": true}

// productionFiles lists the Go sources under internal/ that are not tests, as slash paths relative to the repository.
func productionFiles(t *testing.T) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(filepath.Join(repoRoot, "internal"), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") {
			rel, _ := filepath.Rel(repoRoot, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func packagesNeedingIsolation(t *testing.T) map[string]bool {
	t.Helper()
	need := map[string]bool{}
	for p := range isolatedAlways {
		need[p] = true
	}
	for _, f := range productionFiles(t) {
		if strings.HasPrefix(f, "internal/testenv/") || strings.HasPrefix(f, "internal/architecture/") {
			continue
		}
		src, err := os.ReadFile(filepath.Join(repoRoot, f))
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range homeResolvers {
			if strings.Contains(string(src), r) {
				need[path.Dir(f)] = true
			}
		}
	}
	return need
}

func TestArchTestsNeverTouchTheRealHome(t *testing.T) {
	for dir := range packagesNeedingIsolation(t) {
		if !isolatesItsTests(t, dir) {
			t.Errorf("%s resolves paths under the home or temp folder but no TestMain in its tests calls testenv.Run", dir)
		}
	}
}

func isolatesItsTests(t *testing.T, dir string) bool {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(repoRoot, dir, "*_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(src), "func TestMain(") && strings.Contains(string(src), "testenv.Run(") {
			return true
		}
	}
	return false
}

func TestAPackageWithoutAnIsolatingTestMainIsCaught(t *testing.T) {
	if isolatesItsTests(t, "internal/weburl") {
		t.Fatal("weburl has no TestMain; the check must say so")
	}
	if !isolatesItsTests(t, "internal/cmd") || !isolatesItsTests(t, "internal/config") || !isolatesItsTests(t, "internal/lock") {
		t.Fatal("cmd, config and lock must isolate their tests")
	}
}
