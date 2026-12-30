package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/charmbracelet/x/ansi"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/menu"
	"github.com/kubemoot/kubectl-deck/internal/routes"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// The columns of `kubectl deck list`, as kubectl get lays a table out: uppercase headers, three spaces between columns,
// nothing cut off.
var (
	listColumns     = []string{"NAME", "GROUP", "KIND", colTarget}
	listWideColumns = []string{"NAME", "GROUP", "KIND", colTarget, "PAGE", colState, colLocal, "SOURCE", "LOGIN", "SHOW IN"}
)

const (
	listRoutesColumn = "ROUTES"
	listNone         = "-" // an empty cell: a blank would shift the words of the cells after it in a pipe
	listPadding      = 3
	listTabWidth     = 8
	maxRouteWidth    = 48 // the widest address the ROUTES column shows; -o json has it in full
	glyphUp          = "●"
	glyphIdle        = "○"
	glyphElsewhere   = "◉"
	glyphLost        = "◍"
	glyphStart       = "◌"
)

// listRow is a menu row with the pages it shows on.
type listRow struct {
	menu.Row
	Pages []string
}

// printTable writes the rows as an aligned table. wide adds the columns of a person who wants more, headers says
// whether the first line names the columns, and glyphs puts a dot before the state words.
func printTable(w io.Writer, rows []listRow, wide, headers, glyphs bool) error {
	extra := extraColumns(rows, wide)
	var table [][]string
	if headers {
		cols := slices.Clone(listColumns)
		if wide {
			cols = slices.Clone(listWideColumns)
		}
		for _, c := range extra {
			cols = append(cols, c.name)
		}
		table = append(table, cols)
	}
	for _, r := range rows {
		cells := listCells(r, wide, glyphs)
		for _, c := range extra {
			cells = append(cells, c.cell(r))
		}
		table = append(table, cells)
	}
	return alignTable(w, table)
}

// extraColumn is a column of -o wide that appears only when some listed row has something in it.
type extraColumn struct {
	name string
	cell func(listRow) string
}

// extraColumns are VIA, when an entry says how its page is reached, TAGS, when one has tags, and ROUTES, when a listed
// Service has a public route, so a list that has none of them is laid out as it always was.
func extraColumns(rows []listRow, wide bool) []extraColumn {
	if !wide {
		return nil
	}
	var out []extraColumn
	if anyVia(rows) {
		out = append(out, extraColumn{"VIA", func(r listRow) string { return cell(r.Via) }})
	}
	if slices.ContainsFunc(rows, func(r listRow) bool { return len(r.Tags) > 0 }) {
		out = append(out, extraColumn{"TAGS", func(r listRow) string { return cell(strings.Join(r.Tags, ",")) }})
	}
	if anyRoutes(rows) {
		out = append(out, extraColumn{listRoutesColumn, func(r listRow) string { return routesCell(r.Row) }})
	}
	return out
}

// anyVia says whether a row names the way its page is reached.
func anyVia(rows []listRow) bool {
	return slices.ContainsFunc(rows, func(r listRow) bool { return r.Via != "" })
}

func listCells(r listRow, wide, glyphs bool) []string {
	cells := []string{cell(r.Name), cell(r.Group), cell(r.Kind), cell(r.Where)}
	if !wide {
		return cells
	}
	local := listNone
	if r.LocalPort > 0 {
		local = strconv.Itoa(r.LocalPort)
	}
	return append(cells, cell(strings.Join(r.Pages, ",")), stateCell(r.Row, glyphs), local, cell(entry.SourceWord(r.Source)), cell(loginCell(r.Row)), showInCell(r.ShowIn))
}

// allSkipped says no route was looked at, as the link-check settings leave the routes of the cluster.
func allSkipped(rows []menu.RouteRow) bool {
	skipped := false
	for _, r := range rows {
		switch r.State {
		case routes.StateSkipped:
			skipped = true
		case routes.StateNoURL:
		default:
			return false
		}
	}
	return skipped
}

func anyRoutes(rows []listRow) bool {
	for _, r := range rows {
		if len(r.Routes) > 0 {
			return true
		}
	}
	return false
}

// routesCell is the public route that answers as a web page, with "(+N)" for the others; "none answered" when the Service
// has routes and no route does, and "-" when it has none.
func routesCell(r menu.Row) string {
	switch {
	case len(r.Routes) == 0:
		return listNone
	case r.Public == "" && allSkipped(r.Routes):
		return uncheckedCell(r.Routes)
	case r.Public == "":
		return fmt.Sprintf("none answered (%d)", len(r.Routes))
	case len(r.Routes) > 1:
		return fmt.Sprintf("%s (+%d)", cell(r.Public), len(r.Routes)-1)
	}
	return cell(r.Public)
}

// uncheckedCell names the first address of the routes nothing was sent to, and how many more there are.
func uncheckedCell(rows []menu.RouteRow) string {
	i := slices.IndexFunc(rows, func(r menu.RouteRow) bool { return r.URL != "" })
	if i < 0 {
		return fmt.Sprintf("%s (%d)", routeUnchecked, len(rows))
	}
	text := routeUnchecked + ": " + ansi.Truncate(cell(rows[i].URL), maxRouteWidth, "...")
	if len(rows) > 1 {
		text += fmt.Sprintf(" (+%d)", len(rows)-1)
	}
	return text
}

// writeJSON writes the value as indented JSON, the form of every -o json.
func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// writeJSONLine writes the value as one line of JSON.
func writeJSONLine(w io.Writer, v any) error { return json.NewEncoder(w).Encode(v) }

// showInCell is where the entry is listed: the contexts it names, or "All" when it names none.
func showInCell(showIn []string) string {
	if len(showIn) == 0 {
		return "All"
	}
	return cell(strings.Join(showIn, ","))
}

func cell(s string) string {
	s = sanitize.Line(s)
	if s == "" || ansi.StringWidth(s) == 0 {
		return listNone
	}
	return s
}

// loginCell is who logs in or where the credential is read: never the credential itself.
func loginCell(r menu.Row) string {
	if r.LoginShort != "" {
		return r.LoginShort
	}
	return r.Credential
}

// stateCell is the state of the entry in words, with a dot before them when the output is a terminal that takes color.
func stateCell(r menu.Row, glyphs bool) string {
	glyph, words := glyphIdle, ""
	switch {
	case r.Disabled != "":
		words = "disabled: " + r.Disabled
	case r.Refused != "":
		words = "refused: " + r.Refused
	case r.Kind != entry.KindForward:
		return listNone
	default:
		glyph, words = forwardCell(r.Status)
	}
	if !glyphs {
		return words
	}
	return glyph + " " + words
}

// forwardCell is the dot and the words of the state of a forward.
func forwardCell(status string) (glyph, words string) {
	switch status {
	case "up":
		return glyphUp, "up"
	case menu.StatusElsewhere:
		return glyphElsewhere, menu.StatusElsewhere
	case "starting", "reconnecting":
		return glyphStart, status
	case string(forward.Waiting):
		return glyphIdle, status
	case "lost":
		return glyphLost, "lost"
	}
	return glyphIdle, "idle"
}

// alignTable lays the cells out with text/tabwriter. The writer measures a cell by its characters, and a wide character
// (an East Asian name, an emoji) is two columns, so the layout is made on stand-ins of the cells' display width and the
// real text is put back in their place: every column lines up by what the terminal draws.
func alignTable(w io.Writer, table [][]string) error {
	var stand strings.Builder
	tw := tabwriter.NewWriter(&stand, 0, listTabWidth, listPadding, ' ', 0)
	for _, row := range table {
		cells := make([]string, len(row))
		for i, c := range row {
			cells[i] = strings.Repeat("x", ansi.StringWidth(c))
		}
		if _, err := fmt.Fprintln(tw, strings.Join(cells, "\t")); err != nil {
			return err
		}
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	lines := strings.Split(strings.TrimSuffix(stand.String(), "\n"), "\n")
	for i, line := range lines {
		if _, err := io.WriteString(w, restore(line, table[i])+"\n"); err != nil {
			return err
		}
	}
	return nil
}

// restore puts the real cells back in a line of stand-ins: the stand-in of each cell is as wide as the cell, and the
// spaces after it are the padding, which stay.
func restore(line string, cells []string) string {
	var out strings.Builder
	at := 0
	for _, c := range cells {
		width := ansi.StringWidth(c)
		out.WriteString(c)
		at += width
		for at < len(line) && line[at] == ' ' {
			out.WriteByte(' ')
			at++
		}
	}
	return strings.TrimRight(out.String(), " ")
}

// printNames writes the names one to a line, for scripts.
func printNames(w io.Writer, rows []listRow) error {
	for _, r := range rows {
		if _, err := fmt.Fprintln(w, sanitize.Line(r.Name)); err != nil {
			return err
		}
	}
	return nil
}
