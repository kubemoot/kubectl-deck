package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sharedSettings(t *testing.T, team string) *harness {
	t.Helper()
	h := newHarness(t, sample()...)
	dir := t.TempDir()
	mine := filepath.Join(dir, "settings.json")
	for path, text := range map[string]string{mine: `{"shared":["team.json"]}`, filepath.Join(dir, "team.json"): team} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h.app.settingsFlag, h.cfg = mine, mine
	return h
}

func TestValidateChecksTheSharedFiles(t *testing.T) {
	h := sharedSettings(t, `{"overrides":[{"name":"Grafana","command":["rm"]}]}`)
	err := h.run(t, "settings", "validate", "--settings", h.app.settingsFlag)
	if err == nil || !strings.Contains(h.errOut.String(), `"command" is not allowed`) {
		t.Fatalf("%v %q", err, h.errOut)
	}
	h = sharedSettings(t, `{"overrides":[{"name":"Grafana","group":"Ops"}]}`)
	if err := h.run(t, "settings", "validate", "--settings", h.app.settingsFlag); err != nil {
		t.Fatal(err)
	}
}

func TestListWarnsOfARefusedField(t *testing.T) {
	h := sharedSettings(t, `{"overrides":[{"name":"Grafana","url":"https://example.org/","group":"Ops"}]}`)
	if err := h.run(t, "list", "--settings", h.app.settingsFlag); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.errOut.String(), `"url" is not allowed`) || !strings.Contains(h.out.String(), "Grafana") {
		t.Fatalf("%q %q", h.errOut, h.out)
	}
}
