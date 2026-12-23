package keys

import (
	"strings"
	"testing"
)

func TestReservedIsEveryLetterOfTheTableAndNothingElse(t *testing.T) {
	want := map[string]bool{}
	for _, g := range Table {
		for _, d := range g.Keys {
			for _, r := range d.Letters {
				want[string(r)] = true
			}
		}
	}
	got := Reserved()
	if len(got) != len(want) {
		t.Fatalf("reserved %d keys, the table binds %d", len(got), len(want))
	}
	for k := range want {
		if got[k] == "" {
			t.Errorf("%q is in the table and not reserved", k)
		}
	}
	if len(ReservedList()) != len(got) {
		t.Errorf("the list and the map disagree")
	}
}

func TestEverySingleKeyShownInTheTableIsReserved(t *testing.T) {
	reserved := Reserved()
	for _, g := range Table {
		for _, d := range g.Keys {
			for _, field := range strings.FieldsFunc(d.Keys, func(r rune) bool { return r == ' ' || r == '/' }) {
				if len(field) == 1 && field[0] < 128 && reserved[field] == "" {
					t.Errorf("%q is shown on the %q line and not reserved", field, d.Label)
				}
			}
		}
	}
}

func TestNoLetterIsOwnedTwice(t *testing.T) {
	seen := map[rune]string{}
	for _, g := range Table {
		for _, d := range g.Keys {
			for _, r := range d.Letters {
				if first, dup := seen[r]; dup {
					t.Errorf("%q is the letter of %q and of %q", r, first, d.Label)
				}
				seen[r] = d.Label
			}
		}
	}
}

func TestStaleKeyIsNotReserved(t *testing.T) {
	if _, ok := Reserved()["e"]; ok {
		t.Error("e is no longer a key of the text UI")
	}
}

func TestFListsTheForwardsAndIsReservedSoNoEntryTakesIt(t *testing.T) {
	if got := Reserved()[Forwards]; got != "Forwards" {
		t.Errorf("f is reserved for %q", got)
	}
}

func TestThePortForwardKeyIsReservedAndNamedInTheTable(t *testing.T) {
	if got := Reserved()[PortFwd]; got != "Port-forward" {
		t.Fatalf("the key %q belongs to %q", PortFwd, got)
	}
}

func TestTheReportKeyIsReservedAndIsASymbolNoEntryHotkeyCanBe(t *testing.T) {
	if got := Reserved()[Report]; got != "Report" {
		t.Fatalf("! is the Report line: %q", got)
	}
	for _, r := range Report {
		if r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			t.Fatalf("the report key %q is a letter or digit, which an existing entry may hold", r)
		}
	}
}
