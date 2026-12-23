package entry

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// The values of an entry's Host.
const (
	// HostLocalhost opens a forward on plain localhost, for an application that pins its origin to it.
	HostLocalhost = "localhost"
	// HostEntry opens a forward on <slug>.localhost, the default; it is how an override turns a catalog's
	// HostLocalhost off.
	HostEntry = "entry"
)

// The hosts the settings page offers: an entry chooses between its own address and plain localhost, and an override
// can also say "its own address" to turn off what a catalog row or an annotation chose.
var (
	EntryHosts    = []string{"", HostLocalhost}
	OverrideHosts = []string{"", HostEntry, HostLocalhost}
)

// ValidHost says whether a host setting is one deck knows: empty, HostLocalhost or HostEntry.
func ValidHost(h string) bool { return h == "" || h == HostLocalhost || h == HostEntry }

const (
	// maxLabel is the longest DNS label.
	maxLabel = 63
	// hashLen is how many hex digits of a hash a slug carries.
	hashLen = 8
	// maxSuffix is the most a namespace or a hash adds, so the name keeps at least 22 characters.
	maxSuffix = 40
	// fallbackPrefix starts the slug of a name with no letter or digit in it.
	fallbackPrefix = "entry"
)

// Slug turns a name into a DNS label: lowercase letters, digits and single hyphens, at most 63 characters, never empty.
// Accents fold to their letter, any other character becomes a separator, and a name with nothing left becomes a short
// stable hash of the name.
func Slug(name string) string {
	if s := fold(name); s != "" {
		return s
	}
	return fallbackPrefix + "-" + shortHash(name)
}

// fold keeps the ASCII letters and digits of the name (lowercased, accents folded) and joins the runs between them with
// one hyphen. It returns "" when nothing is left.
func fold(name string) string {
	var b strings.Builder
	gap := false
	for _, r := range norm.NFKD.String(name) {
		switch {
		case unicode.Is(unicode.Mn, r):
			continue // an accent folds into its letter
		case r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			if gap && b.Len() > 0 {
				b.WriteByte('-')
			}
			gap = false
			b.WriteRune(unicode.ToLower(r))
		default:
			gap = true
		}
	}
	return clip(b.String(), maxLabel)
}

// clip cuts a slug to n characters without ending in a hyphen.
func clip(s string, n int) string {
	if len(s) > n {
		s = s[:n]
	}
	return strings.TrimRight(s, "-")
}

func shortHash(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:])[:hashLen]
}

// joined is base and suffix as one label: base is cut so the whole fits.
func joined(base, suffix string) string {
	suffix = clip(suffix, maxSuffix)
	return clip(base, maxLabel-1-len(suffix)) + "-" + suffix
}

// HostLabel is the label put before .localhost in the forward's address, or "" when the forward opens on plain
// localhost. An entry no list has given a slug to gets the slug of its name.
func (e Entry) HostLabel() string {
	if e.Host == HostLocalhost {
		return ""
	}
	if e.Slug != "" {
		return e.Slug
	}
	return Slug(e.Name)
}

// AssignSlugs gives each forward of the list that opens on its own host a slug that no other has. A name's slug is its
// folded name; entries that share one add the namespace, those that still share one add a short hash of the fields that
// tell entries apart (name, context, namespace, target, ports and path), and entries equal in all of those are numbered
// in a fixed order. Every step checks again that no two slugs are equal, so a name that folds to "x-1" cannot take the
// number of another "x". The result does not depend on the order of the list. A hidden entry counts, so hiding one does
// not rename another. Entries that are not forwards, that open on plain localhost, or that belong to another context
// (Elsewhere) are left out, so they take no slug from the ones shown.
func AssignSlugs(es []Entry) {
	var shown []int
	for i := range es {
		if es[i].Kind == KindForward && es[i].Host != HostLocalhost && !es[i].Elsewhere {
			es[i].Slug = Slug(es[i].Name)
			shown = append(shown, i)
		}
	}
	for _, step := range []func(Entry, string) string{withNamespace, withHash} {
		for _, group := range sharing(es, shown) {
			for _, i := range group {
				es[i].Slug = step(es[i], es[i].Slug)
			}
		}
	}
	numberTheRest(es, shown)
}

// numberTheRest numbers the entries that still share a slug, in the order of their stable fields, and skips a number
// whose slug another entry holds.
func numberTheRest(es []Entry, shown []int) {
	used := map[string]bool{}
	for _, i := range shown {
		used[es[i].Slug] = true
	}
	for _, group := range sharing(es, shown) {
		sort.SliceStable(group, func(a, b int) bool { return stableKey(es[group[a]]) < stableKey(es[group[b]]) })
		base := es[group[0]].Slug
		n := 0
		for _, i := range group {
			var next string
			for next == "" || used[next] {
				n++
				next = joined(base, strconv.Itoa(n))
			}
			used[next] = true
			es[i].Slug = next
		}
	}
}

// stableKey is what tells two entries apart without their place in the list.
func stableKey(e Entry) string {
	return strings.Join([]string{e.Name, e.Context, e.Namespace, e.Target, string(e.RemotePort), e.Path, strconv.Itoa(e.LocalPort)}, "\x00")
}

// sharing groups the shown entries that hold the same slug, leaving out those that hold one alone.
func sharing(es []Entry, shown []int) [][]int {
	bySlug := map[string][]int{}
	var order []string
	for _, i := range shown {
		s := es[i].Slug
		if _, seen := bySlug[s]; !seen {
			order = append(order, s)
		}
		bySlug[s] = append(bySlug[s], i)
	}
	var out [][]int
	for _, s := range order {
		if len(bySlug[s]) > 1 {
			out = append(out, bySlug[s])
		}
	}
	return out
}

// withNamespace adds the namespace to a slug; an entry with no namespace keeps it, and the hash step follows.
func withNamespace(e Entry, slug string) string {
	if ns := fold(e.Namespace); ns != "" {
		return joined(slug, ns)
	}
	return slug
}

// withHash adds a short hash of what makes the entry its own.
func withHash(e Entry, slug string) string {
	return joined(slug, shortHash(stableKey(e)))
}
