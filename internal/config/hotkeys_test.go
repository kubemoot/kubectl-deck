package config

import (
	"os"
	"path/filepath"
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

func TestAnExistingFileWithTheHotkeyPIsRefusedNamingTheKeyAndNeverChanged(t *testing.T) {
	for name, body := range map[string]string{
		"an entry":    `{"entries":[{"name":"a","kind":"url","url":"https://a.example","key":"p"}]}`,
		"an override": `{"overrides":[{"name":"a","key":"p"}]}`,
	} {
		path := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := Store{Path: path, StateDir: t.TempDir()}.Load()
		if err == nil || !strings.Contains(err.Error(), `"p" is reserved`) || !strings.Contains(err.Error(), "Port-forward") {
			t.Errorf("%s: %v", name, err)
		}
		if got, _ := os.ReadFile(path); string(got) != body {
			t.Errorf("%s: the file was changed: %s", name, got)
		}
	}
}

func TestTheReportKeyIsRefusedAsAHotkeyAndNoLetterOrDigitFileChanges(t *testing.T) {
	if why := hotkeyProblem(keys.Report); !strings.Contains(why, "is not one letter or digit") {
		t.Fatalf("a symbol was never a valid hotkey, so no settings file can hold %q: %q", keys.Report, why)
	}
	for _, k := range "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789" {
		if label := keys.Reserved()[string(k)]; label == "Report" {
			t.Errorf("%q is a letter or digit and belongs to the Report line", k)
		}
	}
}

func TestASettingsFileWithTheHotkeyWLoads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	body := `{"entries":[{"name":"Wiki","kind":"url","url":"https://a.example","key":"w"}]}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := Store{Path: path, StateDir: t.TempDir()}.Load()
	if err != nil || len(f.Entries) != 1 || f.Entries[0].Hotkey != keys.Repository {
		t.Fatalf("%+v %v", f, err)
	}
}
