package repocheck

import (
	"os"
	"slices"
	"strings"
	"testing"
)

type goreleaserBuilds struct {
	Builds []struct {
		Flags        []string `json:"flags"`
		Ldflags      []string `json:"ldflags"`
		ModTimestamp string   `json:"mod_timestamp"`
	} `json:"builds"`
}

// Two builds of one commit must give the same bytes: no build paths, and no time taken from the clock.
func TestReleaseBuildsAreReproducible(t *testing.T) {
	var cfg goreleaserBuilds
	loadYAML(t, ".goreleaser.yaml", &cfg)
	if len(cfg.Builds) != 1 {
		t.Fatalf("want one build, got %d", len(cfg.Builds))
	}
	build := cfg.Builds[0]
	if !slices.Contains(build.Flags, "-trimpath") || build.ModTimestamp != "{{ .CommitTimestamp }}" {
		t.Errorf("flags %q and mod_timestamp %q", build.Flags, build.ModTimestamp)
	}
	ldflags := strings.Join(build.Ldflags, " ")
	if !strings.Contains(ldflags, "version.Date={{ .CommitDate }}") || strings.Contains(ldflags, "{{ .Date }}") {
		t.Errorf("the date must be the commit's: %q", ldflags)
	}
}

func TestMakeBuildIsReproducible(t *testing.T) {
	data, err := os.ReadFile("Makefile")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"go build -trimpath", "git log -1 --format=%cI", "internal/version.Date=$(DATE)",
		"git rev-parse --short HEAD", "internal/version.Commit=$(COMMIT)"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("the Makefile lacks %q", want)
		}
	}
}
