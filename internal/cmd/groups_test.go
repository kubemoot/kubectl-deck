package cmd

import (
	"strings"
	"testing"
)

func TestTheControllerListsGroupsAndMovesAnEntryToOne(t *testing.T) {
	h := favoriteHarness(t, pagesFile)
	ctl := editController(t, h, func(string) string { return "" })
	if gs := strings.Join(ctl.Groups(), ","); !strings.Contains(gs, "Docs") || !strings.Contains(gs, "Monitoring") {
		t.Fatalf("%s", gs)
	}
	wiki := rowIndex(t, ctl, "Wiki")
	if err := ctl.MoveToGroup(wiki, "Monitoring"); err != nil {
		t.Fatal(err)
	}
	if got := ctl.Rows()[rowIndex(t, ctl, "Wiki")].Group; got != "Monitoring" {
		t.Fatalf("the entry is in its new group: %q", got)
	}
	if err := ctl.MoveToGroup(rowIndex(t, ctl, "Wiki"), "Brand new"); err != nil || !strings.Contains(strings.Join(ctl.Groups(), ","), "Brand new") {
		t.Fatalf("a new group is made: %v %v", err, ctl.Groups())
	}
	if err := ctl.MoveToGroup(0, "  "); err == nil {
		t.Fatal("a group needs a name")
	}
	if err := ctl.MoveToGroup(99, "x"); err == nil {
		t.Fatal("no such entry")
	}
}
