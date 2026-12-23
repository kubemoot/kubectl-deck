package config

import (
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

// hotkeyFiles is a settings file that gives an entry the key, and one that gives it to an override.
func hotkeyFiles(key string) map[string]*File {
	return map[string]*File{
		"entry":    {Entries: []entry.Entry{{Name: "a", Kind: entry.KindURL, URL: "https://a.example", Hotkey: key}}},
		"override": {Overrides: []entry.Override{{Name: "Grafana", Hotkey: key}}},
	}
}

func TestTheHotkeyRIsRefusedOnAnEntryAndOnAnOverrideNamingThePodChooser(t *testing.T) {
	want := `"R" is reserved: the text UI uses it for "Pod"`
	for name, f := range hotkeyFiles("R") {
		if err := f.check(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTheLowercaseRStaysTheRefreshKeyAndOtherLettersStayFree(t *testing.T) {
	for name, f := range hotkeyFiles("r") {
		if err := f.check(); err == nil || !strings.Contains(err.Error(), `"r" is reserved`) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, f := range hotkeyFiles("e") {
		if err := f.check(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
