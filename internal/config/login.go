package config

import (
	"slices"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

// SetLoginCredential saves a credential for a discovered entry in the settings, as an override scoped to one context: the
// token of one cluster means nothing in another. It is the person's yes made permanent, so only a caller that has just
// been told yes may call it. An override of the entry for that context only gets the credential; otherwise a new one is
// made from the entry's general override, when there is one, so a rename or a group carries over.
func (s Store) SetLoginCredential(name, kubeContext string, c entry.Credential) error {
	return s.Update(func(f *File) error {
		only := []string{kubeContext}
		for i := range f.Overrides {
			if o := &f.Overrides[i]; o.Name == name && slices.Equal(o.ShowIn, only) {
				o.Credential = &c
				return nil
			}
		}
		o := entry.Override{Name: name}
		if i := slices.IndexFunc(f.Overrides, func(g entry.Override) bool { return g.Name == name && len(g.ShowIn) == 0 }); i >= 0 {
			o = f.Overrides[i]
		}
		o.ShowIn, o.Credential = only, &c
		f.Overrides = append(f.Overrides, o)
		return nil
	})
}
