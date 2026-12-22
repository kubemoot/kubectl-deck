package config

import (
	"fmt"
	"slices"
	"strings"
)

// AllName is the page deck adds itself: every group.
const AllName = "All"

// Page is one custom menu, shown as a tab: an ordered list of groups. A page shows each group in this order, with the
// group's entries in the group's order.
type Page struct {
	Name   string   `json:"name"`
	Groups []string `json:"groups,omitempty"`
	// Favorite is the name of the one entry Ctrl+Enter (or o) opens on this page. It names an entry as the menu shows
	// it; an entry that is not on the page right now leaves it as it is.
	Favorite string `json:"favorite,omitempty"`
	// ShowIn lists the kubeconfig contexts whose tab bar has this page; empty means every context.
	ShowIn []string `json:"showIn,omitempty"`
}

// Shows reports whether a list of contexts (a ShowIn) includes the context deck is in. An empty list means every
// context, and so does an empty context (a caller that does not know one).
func Shows(showIn []string, context string) bool {
	return len(showIn) == 0 || context == "" || slices.Contains(showIn, context)
}

// IsEmpty says the page lists no group, so it shows nothing.
func (p Page) IsEmpty() bool { return len(p.Groups) == 0 }

// HasGroup says whether the page lists the group, without regard to case.
func (p Page) HasGroup(name string) bool { return indexFold(p.Groups, name) >= 0 }

// indexFold is the position of name in list without regard to case, or -1.
func indexFold(list []string, name string) int {
	for i, s := range list {
		if strings.EqualFold(s, name) {
			return i
		}
	}
	return -1
}

// pageProblems applies the rules a schema cannot state: page names are unique and are not the name deck uses for its
// own page, and a page lists each group once.
func pageProblems(pages []Page) []string {
	var problems []string
	seen := map[string]bool{}
	for i, p := range pages {
		key := strings.ToLower(p.Name)
		switch {
		case key == strings.ToLower(AllName):
			problems = append(problems, fmt.Sprintf("/pages/%d/name: %q is the page deck adds itself; set showAll to false to leave it out", i, p.Name))
		case seen[key]:
			problems = append(problems, fmt.Sprintf("/pages/%d/name: %q is used twice", i, p.Name))
		}
		seen[key] = true
		problems = append(problems, nameListProblems(fmt.Sprintf("/pages/%d/groups", i), p.Groups, "group")...)
	}
	return problems
}

// nameListProblems refuses an empty name and a name listed twice (without regard to case).
func nameListProblems(at string, list []string, what string) []string {
	var problems []string
	seen := map[string]bool{}
	for _, n := range list {
		key := strings.ToLower(n)
		switch {
		case n == "":
			problems = append(problems, fmt.Sprintf("%s: an empty %s name matches nothing; remove it", at, what))
		case seen[key]:
			problems = append(problems, fmt.Sprintf("%s: the %s %q is listed twice", at, what, n))
		}
		seen[key] = true
	}
	return problems
}
