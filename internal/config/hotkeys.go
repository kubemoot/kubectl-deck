package config

import (
	"fmt"
	"unicode"

	"github.com/kubemoot/kubectl-deck/internal/keys"
)

// hotkeyProblem returns what is wrong with a hotkey, or "".
func hotkeyProblem(key string) string {
	r := []rune(key)
	switch {
	case key == "":
		return ""
	case len(r) != 1 || r[0] > unicode.MaxASCII || (!unicode.IsLetter(r[0]) && !unicode.IsDigit(r[0])):
		return fmt.Sprintf("%q is not one letter or digit", key)
	case keys.Reserved()[key] != "":
		return fmt.Sprintf("%q is reserved: the text UI uses it for %q", key, keys.Reserved()[key])
	default:
		return ""
	}
}

// hotkeyProblems checks every hotkey of the entries and overrides: one letter or digit, not a built-in key, and each
// used once across both lists.
func (f *File) hotkeyProblems() []string {
	var problems []string
	used := map[string]string{}
	check := func(path, key string) {
		if key == "" {
			return
		}
		if why := hotkeyProblem(key); why != "" {
			problems = append(problems, fmt.Sprintf("%s/key: %s", path, why))
			return
		}
		if first, ok := used[key]; ok {
			problems = append(problems, fmt.Sprintf("%s/key: %q is already the key of %s", path, key, first))
			return
		}
		used[key] = path
	}
	for i, e := range f.Entries {
		check(fmt.Sprintf("/entries/%d", i), e.Hotkey)
	}
	for i, o := range f.Overrides {
		check(fmt.Sprintf("/overrides/%d", i), o.Hotkey)
	}
	return problems
}
