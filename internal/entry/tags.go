package entry

import (
	"slices"
	"strings"
)

// The limits of an entry's tags.
const (
	MaxTags   = 32
	MaxTagLen = 32
)

// ValidTag says whether the word is a tag: lowercase letters, digits and hyphens, at most MaxTagLen of them.
func ValidTag(tag string) bool {
	if tag == "" || len(tag) > MaxTagLen {
		return false
	}
	return strings.IndexFunc(tag, func(r rune) bool { return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' }) < 0
}

// SplitTags splits a list written with commas or spaces into its words, in order and without repeats. The words are not
// checked.
func SplitTags(list string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r' }) {
		if !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out
}

// ParseTags splits a list into the tags it holds; bad are the words that are not tags, or that are past MaxTags.
func ParseTags(list string) (tags, bad []string) {
	for _, w := range SplitTags(list) {
		if ValidTag(w) && len(tags) < MaxTags {
			tags = append(tags, w)
		} else {
			bad = append(bad, w)
		}
	}
	return tags, bad
}

// HasTags says whether have holds every tag of want.
func HasTags(have, want []string) bool {
	for _, w := range want {
		if !slices.Contains(have, w) {
			return false
		}
	}
	return true
}
