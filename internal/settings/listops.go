package settings

import (
	"fmt"
	"strconv"
	"strings"
)

// uniqueCopy is "<name> copy", or "<name> copy 2" and so on: the first that is not in taken, a set of lower-case names
// the caller builds (pages and entries each reserve their own).
func uniqueCopy(name string, taken map[string]bool) string {
	candidate := name + " copy"
	for n := 2; taken[strings.ToLower(candidate)]; n++ {
		candidate = fmt.Sprintf("%s copy %d", name, n)
	}
	return candidate
}

// moveLastAfter moves the last item of the list (a new copy) to just after the item at from.
func moveLastAfter[T any](list []T, from int) {
	at := len(list) - 1
	if from < 0 || from >= at {
		return
	}
	last := list[at]
	copy(list[from+2:], list[from+1:at])
	list[from+1] = last
}

// swapAt swaps the items at i and j and says whether it did: it does nothing when either is outside the list.
func swapAt[T any](list []T, i, j int) bool {
	if i < 0 || j < 0 || i >= len(list) || j >= len(list) {
		return false
	}
	list[i], list[j] = list[j], list[i]
	return true
}

// formError words a form that could not be read, apart from any field.
func formError(err error) error { return fmt.Errorf("the form could not be read: %w", err) }

// atoi reads a whole number from a form value, 0 when it is empty or not one.
func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}
