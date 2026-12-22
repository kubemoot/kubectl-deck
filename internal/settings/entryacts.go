package settings

import (
	"net/http"
	"slices"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/entry"
)

// groupEnds says whether the entry is the first and the last of its group in the menu, so its Move up or Move down is
// disabled.
func groupEnds(merged []entry.Entry, name string) (first, last bool) {
	i := slices.IndexFunc(merged, func(e entry.Entry) bool { return e.Name == name })
	if i < 0 {
		return true, true
	}
	return groupNeighbour(merged, i, -1) < 0, groupNeighbour(merged, i, 1) < 0
}

// groupNeighbour is the index of the nearest entry of the same group before (step -1) or after (step 1) the entry at i,
// or -1.
func groupNeighbour(merged []entry.Entry, i, step int) int {
	group := strings.ToLower(merged[i].Group)
	for j := i + step; j >= 0 && j < len(merged); j += step {
		if strings.ToLower(merged[j].Group) == group {
			return j
		}
	}
	return -1
}

// moveEntry swaps the entry with its neighbour in the same group, up or down, as the menu shows it, and saves the menu
// order at once, as the text UI does. At either end of the group it does nothing.
func (s *Server) moveEntry(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		s.finish(w, r, selection{cat: catEntries}, saved, formError(err), "")
		return
	}
	was, dir := r.PostFormValue("was"), r.PostFormValue("dir")
	moved := false
	out, err := s.submit(func(f *config.File) error {
		merged := f.Merge(s.discovered(), s.viewed())
		i := slices.IndexFunc(merged, func(e entry.Entry) bool { return e.Name == was })
		if i < 0 {
			return nil
		}
		step := -1
		if dir == "down" {
			step = 1
		}
		moved = f.MoveInGroup(merged, was, step)
		return nil
	})
	s.finishMove(w, r, selection{cat: catEntries, item: was, focus: dir}, out, err, moved)
}

// hideDiscovered hides a discovered entry, or shows it again when it is hidden, with an override in the settings file.
func (s *Server) hideDiscovered(w http.ResponseWriter, r *http.Request) {
	was := r.PostFormValue("was")
	out, err := s.submit(func(f *config.File) error {
		i := slices.IndexFunc(s.discovered(), func(d entry.Entry) bool { return firstNonEmpty(d.Key, d.Name) == was })
		if i < 0 {
			return nil
		}
		o, ok := s.overrideIn(f, was)
		hidden := ok && o.Hide != nil && *o.Hide
		f.SetHidden(s.discovered()[i], !hidden)
		return nil
	})
	s.finish(w, r, selection{cat: catDiscovered, item: was}, out, err, "hide changed")
}
