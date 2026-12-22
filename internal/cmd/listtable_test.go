package cmd

import (
	"bytes"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/menu"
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
