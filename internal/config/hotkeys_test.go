package config

import (
	"os"
	"strings"
	"testing"
	"unicode"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/keys"
)

func TestAReservedHotkeyIsRefusedNamingTheKeyAndItsAction(t *testing.T) {
	for key, action := range map[string]string{"m": "Mouse on/off", "D": "Duplicate", "v": "Help", "x": "Context"} {
		f := &File{Entries: []entry.Entry{{Name: "a", Kind: entry.KindURL, URL: "https://a.example", Hotkey: key}}}
		err := f.check()
		if err == nil || !strings.Contains(err.Error(), `"`+key+`" is reserved`) || !strings.Contains(err.Error(), action) {
			t.Errorf("%s: %v", key, err)
		}
	}
}

func TestEIsFreeSinceItIsNoLongerAKey(t *testing.T) {
	f := &File{Entries: []entry.Entry{{Name: "a", Kind: entry.KindURL, URL: "https://a.example", Hotkey: "e"}}}
	if err := f.check(); err != nil {
		t.Errorf("e is free: %v", err)
	}
}

// keyRowOfTheSettingsPage is the table row of docs/settings.md that explains an entry's key.
func keyRowOfTheSettingsPage(t *testing.T) string {
	t.Helper()
	doc, err := os.ReadFile("../../docs/settings.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(string(doc), "\n") {
		if strings.HasPrefix(l, "| `key` | all |") {
			return l
		}
	}
	t.Fatal("docs/settings.md has no row for the key of an entry")
	return ""
}

func TestTheSettingsPageListsEveryReservedKey(t *testing.T) {
	line := keyRowOfTheSettingsPage(t)
	for _, k := range keys.ReservedList() {
		if !unicode.IsLetter([]rune(k)[0]) {
			continue // a digit opens a page, and a symbol cannot be a hotkey
		}
		if !strings.Contains(line, " "+k+" ") && !strings.Contains(line, "`"+k+" ") && !strings.Contains(line, " "+k+"`") {
			t.Errorf("docs/settings.md does not list the reserved key %q", k)
		}
	}
}

func TestTheHotkeyFIsRefusedOnAnEntryAndOnAnOverrideNamingTheForwardsList(t *testing.T) {
	entryFile := &File{Entries: []entry.Entry{{Name: "a", Kind: entry.KindURL, URL: "https://a.example", Hotkey: "f"}}}
	overrideFile := &File{Overrides: []entry.Override{{Name: "Grafana", Hotkey: "f"}}}
	for name, f := range map[string]*File{"entry": entryFile, "override": overrideFile} {
		err := f.check()
		if err == nil || !strings.Contains(err.Error(), `"f" is reserved: the text UI uses it for "Forwards"`) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
