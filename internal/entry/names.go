package entry

import "strings"

// Names are what one thing that was made from an entry can be called: its name, the plain name before a clash added its
// namespace, and the name it had before a settings file or a shared file renamed it.
type Names struct{ Name, Base, Former string }

// ByName are the items the first of these rules keeps any of: the exact name, the name without regard to case, the plain
// name, the former name. It is the one place a name a person typed is matched, for entries and for forwards that are up.
func ByName[T any](items []T, name string, of func(T) Names) []T {
	rules := []func(Names) bool{
		func(n Names) bool { return n.Name == name },
		func(n Names) bool { return strings.EqualFold(n.Name, name) },
		func(n Names) bool { return n.Base != "" && strings.EqualFold(n.Base, name) },
		func(n Names) bool { return n.Former != "" && strings.EqualFold(n.Former, name) },
	}
	for _, keeps := range rules {
		var found []T
		for _, item := range items {
			if keeps(of(item)) {
				found = append(found, item)
			}
		}
		if len(found) > 0 {
			return found
		}
	}
	return nil
}
