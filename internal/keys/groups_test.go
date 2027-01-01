package keys

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// The help's groups, in order, each with its labels.
var wantGroups = []string{
	"Move around: Select, First/Last, Page up/down, Page, Filter, Move page",
	"Open: Open, Port-forward, Favorite, Set favorite, Pod",
	"Look: Details, Forwards, Command, Doctor, Annotate, Check, All services, Copy address",
	"Change: Settings, Credential, Duplicate, Context, Mouse on/off",
	"Arrange: Reorder, Move to group, Hide, Hidden, Delete",
	"Help and quit: Help, Report, Cancel, Quit",
}

func TestTheGroupTitlesAndTheirOrder(t *testing.T) {
	var got []string
	for _, g := range Table {
		labels := make([]string, len(g.Keys))
		for i, d := range g.Keys {
			labels[i] = d.Label
		}
		got = append(got, g.Title+": "+strings.Join(labels, ", "))
	}
	if !slices.Equal(got, wantGroups) {
		t.Fatalf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(wantGroups, "\n"))
	}
}

// kept is a digest of each line's keys, description, press, header flag and letters, so a line that is lost or changed
// by accident fails. Help and Command are spelled out in their own test.
var kept = map[string]string{
	"Select": "28061d45ba9b", "First/Last": "0bb4fd01562d", "Page up/down": "50b9bab768dc", "Move page": "534d5c2e00d7",
	"Page": "517af74daec8", "Filter": "02dcd79ea88a", "Open": "e6666b244329", "Details": "209b3f2c1ae8",
	"Port-forward": "079b934d92d2", "Credential": "cf00071bbc6d", "Favorite": "ec70dbcec690",
	"Set favorite": "c8650d30e7c1", "Context": "d16f87dc6d16", "Forwards": "3f5b3425d988", "Pod": "9599ebb12b2c",
	"Annotate": "401a2e66b7de", "Settings": "4ddc7dd4a837", "Check": "9aae93ed2ba7", "Duplicate": "80071c0797e6",
	"Copy address": "c276ff100723", "Mouse on/off": "5ec8567d3fa8", "Reorder": "9c33f31de1c6",
	"Move to group": "79b293b97a59", "Hide": "cfa00174505a", "Hidden": "8a13b29ee7a4", "Delete": "5270aed70f46",
	"Report": "6453af8bd2dc", "Cancel": "aaf6dac7fd15", "Quit": "e10e6c07735b",
}

func lines() map[string]Def {
	out := map[string]Def{}
	for _, g := range Table {
		for _, d := range g.Keys {
			out[d.Label] = d
		}
	}
	return out
}

func TestNoKeyOfTheTableIsLostOrChanged(t *testing.T) {
	have := lines()
	for label, want := range kept {
		d, ok := have[label]
		if !ok {
			t.Errorf("%q is gone", label)
			continue
		}
		sum := sha256.Sum256([]byte(fmt.Sprintf("%q %q %q %v %q", d.Keys, d.Desc, d.Press, d.Header, d.Letters)))
		if got := fmt.Sprintf("%x", sum[:6]); got != want {
			t.Errorf("%q changed: %+v", label, d)
		}
	}
}

func TestTheHelpLineSaysWhatItsLinkKeysOpen(t *testing.T) {
	help := lines()["Help"]
	if help.Keys != Help || help.Press != Help || !help.Header || !strings.HasSuffix(help.Desc, "w opens deck on GitHub, v its releases") {
		t.Errorf("%+v", help)
	}
	if got, ok := Reserved()[Repository]; ok {
		t.Errorf("w must stay free for an entry's hotkey, reserved for %q", got)
	}
}

func TestTheCommandLineSaysWhereItsKeyIsPressed(t *testing.T) {
	command := lines()["Command"]
	if command.Keys != Command || command.Press != Command || command.Header || command.Letters != Command {
		t.Errorf("%+v", command)
	}
	for _, want := range []string{"press : in the menu", "after kubectl deck", "status grafana", "routes headlamp", "esc closes it"} {
		if !strings.Contains(command.Desc, want) {
			t.Errorf("the command line lacks %q: %s", want, command.Desc)
		}
	}
}
