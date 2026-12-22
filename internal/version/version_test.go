package version

import (
	"strings"
	"testing"
)

func TestStringNamesTheStampedValues(t *testing.T) {
	oldV, oldC, oldD := Version, Commit, Date
	t.Cleanup(func() { Version, Commit, Date = oldV, oldC, oldD })
	Version, Commit, Date = "1.2.3", "abc1234", "2026-12-20"
	got := String()
	for _, want := range []string{"1.2.3", "abc1234", "2026-12-20"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q lacks %q", got, want)
		}
	}
}

func TestDefaultsHoldNoRealVersion(t *testing.T) {
	if devVersion != "0.0.0" {
		t.Fatalf("the unstamped version must be 0.0.0, got %s", devVersion)
	}
}

func TestReleasesURLAddsOneSlashSegment(t *testing.T) {
	for _, in := range []string{"https://example.org/r", "https://example.org/r/"} {
		if got := ReleasesURL(in); got != "https://example.org/r/releases" {
			t.Errorf("%q gave %q", in, got)
		}
	}
}
