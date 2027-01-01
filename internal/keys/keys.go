// Package keys holds the key table of the text UI: every key the menu binds, in the groups the help screen shows. The
// text UI draws its header and help from it, and the settings validation reserves exactly its letters, so a key the
// menu uses cannot be given to an entry, and a key an entry may take cannot be one the menu uses. The package
// imports nothing, so both can depend on it.
package keys

import "sort"

// The keys other code names. Each is the key as the terminal reports it.
const (
	Enter      = "enter"
	Esc        = "esc"
	Quit       = "q"
	Help       = "?"
	Filter     = "/"
	Refresh    = "r"
	Favorite   = "o"
	MarkFav    = "*"
	MoveGroup  = "M"
	Context    = "x"
	Credential = "c"
	Copy       = "y"
	PortFwd    = "p"
	Duplicate  = "D"
	Mouse      = "m"
	Settings   = "s"
	Releases   = "v"
	Repository = "w" // read by the help screen only, so not reserved: an entry's hotkey may be w
	Hide       = "h"
	Hidden     = "a"
	Delete     = "d"
	Forwards   = "f"
	Replica    = "R"
	Details    = "space"
	Report     = "!"
	Command    = ":"
	Annotate   = "@"
	// AllServices is a symbol, so no entry's hotkey can hold it.
	AllServices = "."
	// Doctor is a symbol too, so a hotkey a settings file already has keeps working.
	Doctor = "="
)

// Labels the key lines look up.
const (
	LabelSelect = "Select"
	LabelFilter = "Filter"
	LabelMouse  = "Mouse on/off"
)

// Def is one line of the key table, which both the header's hints and the help screen are drawn from, so they cannot
// disagree: the keys as shown, the short label, what it does in the help, and the key a click on the hint presses.
// Letters are the single characters the line binds, which no entry's hotkey may take.
type Def struct {
	Keys    string
	Label   string
	Desc    string
	Press   string
	Header  bool // the header's grid shows it
	Letters string
}

// Group is a titled run of the key table.
type Group struct {
	Title string
	Keys  []Def
}

// Table is every key, in the groups the help screen shows.
var Table = []Group{
	{"Move around", []Def{
		{"↑↓ j/k", LabelSelect, "select the row above or below", "", true, "jk"},
		{"g/G Home/End", "First/Last", "the first or the last row", "", false, "gG"},
		{"PgUp/PgDn", "Page up/down", "a screenful up or down", "", false, ""},
		{"tab", "Page", "next page; shift+tab goes back, 1 to 9 opens that page", "tab", true, "123456789"},
		{Filter, LabelFilter, "filter the page by name, group or description, or by tag:<t>; enter keeps it, esc clears it", Filter, true, Filter},
		{"⇧←→", "Move page", "move the current page left or right in the tab bar; the order is saved", "", false, ""},
	}},
	{"Open", []Def{
		{Enter, "Open", "open the selected entry; a public route to its Service that answers opens in place of the port-forward", Enter, true, ""},
		{PortFwd, "Port-forward", "open the selected entry through its port-forward even when a public route to its Service answers; Enter opens the route", PortFwd, false, PortFwd},
		{"^↵ o", "Favorite", "open the page's favorite entry, whatever is selected; Ctrl+Enter and Shift+Enter work where the terminal tells them from Enter, and o always works", Favorite, true, Favorite},
		{MarkFav, "Set favorite", "make the selected entry the favorite of this page, or clear it when it already is; the page keeps one", MarkFav, false, MarkFav},
		{Replica, "Pod", "choose the pod the selected forward goes to, from the pods of its Service or workload; this run only, on the same local port, and a forward another terminal holds is not changed", Replica, false, Replica},
	}},
	{"Look", []Def{
		{Details, "Details", "the selected entry's details in a panel: readiness, pods, probes, restarts, endpoints and routes; it scrolls, and space, esc or q closes it", Details, false, ""},
		{Forwards, "Forwards", "list every forward that is up in any terminal, in a panel over the menu; s stops only that forward (for one another terminal holds it asks first), esc closes it", Forwards, false, Forwards},
		{Command, "Command", "press : in the menu to type a deck command without leaving it: what you would type after kubectl deck, such as status grafana or routes headlamp; it starts filled with open and the selected entry, enter runs it and its output shows in a panel; up and down recall earlier commands, ctrl+u clears the line, ctrl+w deletes a word, esc closes it", Command, false, Command},
		{Doctor, "Doctor", "say why the selected entry's page does not load, and how to fix it, as kubectl deck doctor prints it", Doctor, false, Doctor},
		{Annotate, "Annotate", "show the annotations of the selected entry's Service, as kubectl deck annotate prints them", Annotate, false, Annotate},
		{Refresh, "Check", "check the links again", Refresh, false, Refresh},
		{AllServices, "All services", "show the Services of the namespace whose ports look like HTTP, in place of the menu, and go back; Enter opens one as open svc/<name> does; nothing is saved", AllServices, false, AllServices},
		{Copy, "Copy address", "copy the selected entry's address, never its credential", Copy, false, Copy},
	}},
	{"Change", []Def{
		{Settings, "Settings", "open the settings page in your browser", Settings, true, Settings},
		{Credential, "Credential", "set the credential of the selected entry, in the settings page", Credential, false, Credential},
		{Duplicate, "Duplicate", "copy the selected entry into a new one in the settings page, named \"<name> copy\", with no hotkey", Duplicate, false, Duplicate},
		{Context, "Context", "switch to another kubeconfig context for this run: the pages and entries follow it, the forwards of the old one keep running, and the kubeconfig is not changed", Context, false, Context},
		{Mouse, LabelMouse, "turn mouse capture off to select text with the mouse, or on again; with it off, clicks do nothing", Mouse, true, Mouse},
	}},
	{"Arrange", []Def{
		{"J/K ⇧↑↓", "Reorder", "move the entry down or up inside its group; the order of the group is saved", "", true, "JK"},
		{MoveGroup, "Move to group", "choose the group the selected entry belongs to; type a new name to make a group", MoveGroup, false, MoveGroup},
		{Hide, "Hide", "hide the entry, or unhide it when hidden rows are shown", Hide, true, Hide},
		{Hidden, "Hidden", "show or hide the hidden rows", Hidden, false, Hidden},
		{Delete, "Delete", "delete an entry of your settings file (y confirms)", Delete, true, Delete},
	}},
	{"Help and quit", []Def{
		{Help, "Help", "this help; ↑↓ j/k, PgUp/PgDn, g/G, Home/End and the wheel scroll it; ?, esc or q closes it; w opens deck on GitHub, v its releases", Help, true, Help + Releases},
		{Report, "Report", "report a bug or request a feature: a panel asks which, then shows exactly what would be filled in before anything opens; works in the menu and the help, not while typing a filter, and not inside a picker or the forwards panel", Report, false, Report},
		{Esc, "Cancel", "cancel a picker or a question; in the filter, clear it", Esc, false, ""},
		{Quit, "Quit", "quit (ctrl+c does too) and stop the forwards this deck started", Quit, true, Quit},
	}},
}

// Reserved maps each single character the key table binds to the label of the line that owns it.
func Reserved() map[string]string {
	out := map[string]string{}
	for _, g := range Table {
		for _, d := range g.Keys {
			for _, r := range d.Letters {
				out[string(r)] = d.Label
			}
		}
	}
	return out
}

// ReservedList is the reserved characters in a stable order: letters and symbols, then digits.
func ReservedList() []string {
	m := Reserved()
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
