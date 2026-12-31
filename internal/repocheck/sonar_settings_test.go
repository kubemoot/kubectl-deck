package repocheck

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	sonarSettings = ".github/sonar-project.properties"
	sonarAction   = "SonarSource/sonarqube-scan-action@"
)

// sonarScans is the arguments of every SonarQube scan in the workflows, by workflow file and job.
func sonarScans(t *testing.T) map[string]string {
	t.Helper()
	files, err := filepath.Glob(".github/workflows/*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	scans := map[string]string{}
	for _, file := range files {
		for name, job := range loadWorkflow(t, filepath.Base(file)).Jobs {
			addScans(scans, file+", job "+name, job)
		}
	}
	return scans
}

func addScans(scans map[string]string, where string, job wfJob) {
	for _, s := range job.Steps {
		if strings.HasPrefix(s.Uses, sonarAction) {
			scans[where] = fmt.Sprint(s.With["args"])
		}
	}
}

// The scanner looks for its settings at the repository root unless a scan names the file, and a scan without them
// would analyze with no project key and no exclusions.
func TestEverySonarScanNamesTheSettingsFile(t *testing.T) {
	if _, err := os.Stat(sonarSettings); err != nil {
		t.Fatal(err)
	}
	scans := sonarScans(t)
	if len(scans) == 0 {
		t.Error("no workflow runs a SonarQube scan")
	}
	for where, args := range scans {
		if !strings.Contains(args, "-Dproject.settings="+sonarSettings) {
			t.Errorf("%s: the scan does not name %s: %q", where, sonarSettings, args)
		}
	}
}
