package config

import (
	"errors"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

func groupFixture() (*File, []entry.Entry) {
	f := &File{
		Pages:     []Page{{Name: "Lab", Groups: []string{"Tools", "Obs"}, Favorite: "Wiki"}},
		Groups:    []Group{{Name: "Tools", Entries: []string{"Wiki"}}, {Name: "Obs"}, {Name: "Empty"}},
		Entries:   []entry.Entry{{Name: "Wiki", Kind: "url", URL: "https://w.example", Group: "Tools"}},
		Overrides: []entry.Override{{Name: "grafana", Group: "Obs"}},
	}
	disc := []entry.Entry{{Name: "grafana", Kind: "forward", Source: entry.SourceCatalog, Group: "Monitoring"}, {Name: "argo", Kind: "forward", Source: entry.SourceService}}
	return f, disc
}

func TestEveryEntryIsInOneGroupAndAnEmptyGroupIsKept(t *testing.T) {
	f, disc := groupFixture()
	got := f.Merge(disc, "")
	groups := map[string]string{}
	for _, e := range got {
		groups[e.Name] = e.Group
	}
	if groups["Wiki"] != "Tools" || groups["grafana"] != "Obs" || groups["argo"] != "Other" {
		t.Fatalf("an override sets the group of a discovered entry, and the rest are in Other: %v", groups)
	}
	if names := strings.Join(f.GroupNames(got), ","); names != "Tools,Obs,Empty,Other" {
		t.Fatalf("the file's groups in order (the empty one kept), then Other last: %s", names)
	}
}

func TestRenamingAGroupUpdatesPagesEntriesAndOverridesInOneSave(t *testing.T) {
	f, _ := groupFixture()
	if err := f.RenameGroup("Obs", "Observability"); err != nil {
		t.Fatal(err)
	}
	if f.Pages[0].Groups[1] != "Observability" || f.Overrides[0].Group != "Observability" || f.Groups[1].Name != "Observability" {
		t.Fatalf("%+v %+v", f.Pages, f.Overrides)
	}
	if err := f.RenameGroup("Tools", "Observability"); err == nil {
		t.Fatal("a name another group has is refused")
	}
	if err := f.RenameGroup("Tools", "Utilities"); err != nil || f.Entries[0].Group != "Utilities" || f.Pages[0].Groups[0] != "Utilities" {
		t.Fatalf("the group of a file entry follows: %+v %v", f.Entries, err)
	}
	if err := f.RenameGroup("Utilities", "  "); err == nil {
		t.Fatal("a group needs a name")
	}
}

func TestDeletingAGroupMovesItsEntriesToOtherAndNeverDeletesAPage(t *testing.T) {
	f, disc := groupFixture()
	f.DeleteGroup("Tools", f.Merge(disc, ""))
	if len(f.Pages) != 1 || f.Pages[0].Groups[0] != "Obs" || len(f.Pages[0].Groups) != 1 {
		t.Fatalf("the page stays and drops the group: %+v", f.Pages)
	}
	for _, e := range f.Merge(disc, "") {
		if e.Name == "Wiki" && e.Group != "Other" {
			t.Fatalf("its entries go to Other: %+v", e)
		}
	}
	if _, ok := f.FindGroup("Tools"); ok {
		t.Fatal("the group is gone")
	}
}

func TestMovingAnEntryToAnotherGroupLeavesTheOldListAndKeepsOrderInTheNew(t *testing.T) {
	f, disc := groupFixture()
	menu := f.Merge(disc, "")
	var wiki, graf entry.Entry
	for _, e := range menu {
		switch e.Name {
		case "Wiki":
			wiki = e
		case "grafana":
			graf = e
		}
	}
	f.SetGroup(wiki, "Obs")
	f.SetGroup(graf, "Obs")
	if g, _ := f.FindGroup("Tools"); len(g.Entries) != 0 {
		t.Fatalf("it leaves the list of the old group: %+v", g)
	}
	if g, _ := f.FindGroup("Obs"); strings.Join(g.Entries, ",") != "Wiki,grafana" || f.Entries[0].Group != "Obs" {
		t.Fatalf("it goes last, and a file entry sets its own group: %+v %+v", g, f.Entries)
	}
	f.SetGroup(graf, "Fresh")
	if _, ok := f.FindGroup("Fresh"); !ok || f.Overrides[0].Group != "Fresh" {
		t.Fatalf("a new group is made, and a discovered entry moves by override: %+v", f.Overrides)
	}
}

func TestPageGroupsAddRemoveAndMove(t *testing.T) {
	f, _ := groupFixture()
	if err := f.AddGroupToPage("Lab", "Empty"); err != nil || len(f.Pages[0].Groups) != 3 {
		t.Fatalf("%v %v", err, f.Pages)
	}
	_ = f.AddGroupToPage("Lab", "empty")
	if len(f.Pages[0].Groups) != 3 {
		t.Fatal("a group already listed is not listed twice")
	}
	if !f.MoveGroupInPage("Lab", "Empty", -2) && f.Pages[0].Groups[0] != "Empty" {
		t.Fatalf("%v", f.Pages[0].Groups)
	}
	f.RemoveGroupFromPage("Lab", "Tools")
	if strings.Join(f.Pages[0].Groups, ",") != "Empty,Obs" {
		t.Fatalf("%v", f.Pages[0].Groups)
	}
	if err := f.AddGroupToPage("Nope", "Obs"); err == nil {
		t.Fatal("no such page")
	}
}

func TestRenamingOrDeletingAnEntryFollowsIntoTheGroupListsAndFavorites(t *testing.T) {
	f, _ := groupFixture()
	if err := f.UpdateEntry("Wiki", entry.Entry{Name: "Docs", Kind: "url", URL: "https://w.example", Group: "Tools"}); err != nil {
		t.Fatal(err)
	}
	if g, _ := f.FindGroup("Tools"); g.Entries[0] != "Docs" || f.Pages[0].Favorite != "Docs" {
		t.Fatalf("%+v %+v", g, f.Pages)
	}
	if err := f.DeleteEntry("Docs"); err != nil {
		t.Fatal(err)
	}
	if g, _ := f.FindGroup("Tools"); len(g.Entries) != 0 || f.Pages[0].Favorite != "" {
		t.Fatalf("%+v %+v", g, f.Pages)
	}
}

func TestPlaceAfterPutsACopyRightAfterItsOriginal(t *testing.T) {
	f := &File{Entries: []entry.Entry{{Name: "a", Group: "G", Kind: "url", URL: "https://a.example"}, {Name: "b", Group: "G", Kind: "url", URL: "https://b.example"}, {Name: "a copy", Group: "G", Kind: "url", URL: "https://c.example"}}}
	f.PlaceAfter(f.Merge(nil, ""), "a copy", "a")
	if g, _ := f.FindGroup("G"); strings.Join(g.Entries, ",") != "a,a copy,b" {
		t.Fatalf("%+v", g)
	}
}

func TestGroupRulesAreEnforced(t *testing.T) {
	for want, g := range map[string][]Group{"is listed twice": {{Name: "A"}, {Name: "a"}}, "an empty group name": {{Name: ""}}, "the entry \"x\" is listed twice": {{Name: "A", Entries: []string{"x", "x"}}}} {
		if err := (&File{Groups: g}).check(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestDeletingAGroupMovesADiscoveredEntryGroupedByTheCatalogToo(t *testing.T) {
	f := &File{}
	disc := []entry.Entry{{Name: "Grafana", Group: "Observability", Source: entry.SourceCatalog, Kind: entry.KindForward, Target: "svc/grafana"}}
	f.DeleteGroup("Observability", f.Merge(disc, ""))
	for _, e := range f.Merge(disc, "") {
		if e.Name == "Grafana" && e.Group != OtherGroup {
			t.Fatalf("the catalog's group is deleted and the entry is in %q", e.Group)
		}
	}
}

func TestAddGroupAddsAnEmptyGroupLastAndRefusesABlankOrADuplicateName(t *testing.T) {
	f, _ := groupFixture()
	if err := f.AddGroup("  Net  "); err != nil {
		t.Fatal(err)
	}
	if last := f.Groups[len(f.Groups)-1]; last.Name != "Net" || len(last.Entries) != 0 {
		t.Fatalf("the name is trimmed and the group is empty and last: %+v", f.Groups)
	}
	for _, name := range []string{"", "   ", "tools", "TOOLS"} {
		before := len(f.Groups)
		if err := f.AddGroup(name); err == nil || len(f.Groups) != before {
			t.Errorf("%q is refused and adds nothing: %v", name, err)
		}
	}
	if err := f.AddGroup("Tools"); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("a duplicate is ErrDuplicate: %v", err)
	}
}

func TestMoveGroupReordersTheFileAndKeepsWhatEachGroupHolds(t *testing.T) {
	f, _ := groupFixture()
	names := []string{"Tools", "Obs", "Empty", "Other"}
	if !f.MoveGroup(names, "Empty", -2) {
		t.Fatal("Empty moves up two places")
	}
	var got []string
	for _, g := range f.Groups {
		got = append(got, g.Name)
	}
	if strings.Join(got, ",") != "Empty,Tools,Obs,Other" {
		t.Fatalf("the new order is written: %v", got)
	}
	if g, _ := f.FindGroup("Tools"); len(g.Entries) != 1 || g.Entries[0] != "Wiki" {
		t.Fatalf("a moved group keeps its entries: %+v", g)
	}
	for _, c := range []struct {
		name  string
		delta int
	}{{"Tools", -5}, {"Nope", 1}, {"Tools", 0}, {"Other", 1}} {
		if f.MoveGroup(names, c.name, c.delta) {
			t.Errorf("moving %q by %d is refused", c.name, c.delta)
		}
	}
}

func TestPagesOfGroupListsEachPageThatListsTheGroupWithoutRegardToCase(t *testing.T) {
	f, _ := groupFixture()
	f.Pages = append(f.Pages, Page{Name: "Home", Groups: []string{"obs"}}, Page{Name: "Bare"})
	if got := strings.Join(f.PagesOfGroup("Obs"), ","); got != "Lab,Home" {
		t.Fatalf("pages that list Obs: %q", got)
	}
	if got := f.PagesOfGroup("Empty"); len(got) != 0 {
		t.Fatalf("no page lists Empty: %v", got)
	}
}

func TestEnsureGroupListsAMissingGroupOnceAndLeavesAnExistingOneAlone(t *testing.T) {
	f, _ := groupFixture()
	f.EnsureGroup("Fresh")
	f.EnsureGroup("fresh")
	f.EnsureGroup("Tools")
	count := 0
	for _, g := range f.Groups {
		if strings.EqualFold(g.Name, "fresh") {
			count++
		}
	}
	if count != 1 || len(f.Groups) != 4 {
		t.Fatalf("Fresh is added once and Tools is not duplicated: %+v", f.Groups)
	}
	if g, _ := f.FindGroup("Tools"); len(g.Entries) != 1 {
		t.Fatalf("an existing group keeps its entries: %+v", g)
	}
}
