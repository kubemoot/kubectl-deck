package cmd

import (
	"bytes"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/menu"
	"github.com/kubemoot/kubectl-deck/internal/routes"
)

func TestANameWithALineBreakOrTabStaysOnOneRow(t *testing.T) {
	rows := []listRow{{Row: menu.Row{Name: "a\nb\tc", Group: "g\nh", Kind: "url", Where: "x\ny"}}}
	var table, names bytes.Buffer
	if err := printTable(&table, rows, false, true, false); err != nil {
		t.Fatal(err)
	}
	if err := printNames(&names, rows); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(table.String(), "\n"); n != 2 || !strings.Contains(table.String(), "a b c") {
		t.Errorf("the table has a header and one row:\n%q", table.String())
	}
	if names.String() != "a b c\n" {
		t.Errorf("-o name is one line: %q", names.String())
	}
}

func TestAnUncheckedRouteIsNamedAndALongAddressIsCut(t *testing.T) {
	long := "https://" + strings.Repeat("a", 80) + ".example"
	row := func(urls ...string) menu.Row {
		r := menu.Row{}
		for _, u := range urls {
			r.Routes = append(r.Routes, menu.RouteRow{URL: u, State: routes.StateSkipped})
		}
		return r
	}
	for name, c := range map[string]struct {
		row  menu.Row
		want string
	}{
		"one":        {row("https://a.example"), "found, not checked: https://a.example"},
		"more":       {row("https://a.example", "https://b.example"), "found, not checked: https://a.example (+1)"},
		"no address": {row(""), "found, not checked (1)"},
		"long":       {row(long), "found, not checked: " + long[:maxRouteWidth-3] + "..."},
	} {
		if got := routesCell(c.row); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
