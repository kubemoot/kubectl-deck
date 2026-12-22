package config

import (
	"encoding/json"
	"fmt"
	"net/url"
	"sort"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

// foreign lists, for each kind of entry, the fields of another kind it must not have, with the words that name each.
var foreign = map[string][]struct{ field, words string }{
	entry.KindForward: {{"url", "an address"}, {"command", "a command"}},
	entry.KindURL:     {{"target", "a Service target"}, {"command", "a command"}},
	entry.KindCommand: {{"target", "a Service target"}, {"url", "an address"}},
}

// entryProblems says in words what is wrong with the entries of a file the schema refused: fields of another kind, and
// an address with no scheme. Each line is "/entries/N/kind" or "/entries/N/url" and then the sentence. It reads the
// bytes loosely and returns nothing for a file it cannot read, because the schema's own lines already say that.
func entryProblems(data []byte) []string {
	var doc struct {
		Entries []map[string]json.RawMessage `json:"entries"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return nil
	}
	var out []string
	for i, e := range doc.Entries {
		out = append(out, mixedProblems(i, e)...)
		out = append(out, schemeProblem(i, e)...)
	}
	sort.Strings(out)
	return out
}

func mixedProblems(i int, e map[string]json.RawMessage) []string {
	var kind string
	if json.Unmarshal(e["kind"], &kind) != nil {
		return nil
	}
	var out []string
	for _, f := range foreign[kind] {
		if _, has := e[f.field]; has {
			out = append(out, fmt.Sprintf("/entries/%d/kind: A %s entry cannot also have %s; remove one.", i, kind, f.words))
		}
	}
	return out
}

func schemeProblem(i int, e map[string]json.RawMessage) []string {
	var raw string
	if json.Unmarshal(e["url"], &raw) != nil || raw == "" || schemeStart.MatchString(raw) {
		return nil
	}
	fixed := NormalizeAddress(raw)
	if _, err := url.Parse(fixed); err != nil {
		return nil
	}
	return []string{fmt.Sprintf("/entries/%d/url: The address needs its scheme. Did you mean %s?", i, fixed)}
}
