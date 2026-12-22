package config

import "strings"

// FavoriteOf is the favorite entry of a page, or "" when it has none. The All tab, which deck adds itself, is named
// AllName (or ""), and keeps its favorite at the top of the file.
func (f *File) FavoriteOf(page string) string {
	if isAllPage(page) {
		return f.Favorite
	}
	for _, p := range f.Pages {
		if p.Name == page {
			return p.Favorite
		}
	}
	return ""
}

func isAllPage(page string) bool { return page == "" || strings.EqualFold(page, AllName) }

// SetFavorite makes name the favorite of the page, replacing the one it had; an empty name clears it. It reports
// whether the page exists.
func (f *File) SetFavorite(page, name string) bool {
	if isAllPage(page) {
		f.Favorite = name
		return true
	}
	for i := range f.Pages {
		if f.Pages[i].Name == page {
			f.Pages[i].Favorite = name
			return true
		}
	}
	return false
}

// ToggleFavorite marks name as the favorite of the page, or clears it when it already is. It returns what the page's
// favorite is afterwards, and whether the page exists.
func (f *File) ToggleFavorite(page, name string) (now string, ok bool) {
	if f.FavoriteOf(page) == name {
		name = ""
	}
	if !f.SetFavorite(page, name) {
		return "", false
	}
	return name, true
}

// RenameFavorite carries the favorite along when an entry is renamed: every page that had it now names the new name.
func (f *File) RenameFavorite(from, to string) {
	if from == "" || from == to {
		return
	}
	if f.Favorite == from {
		f.Favorite = to
	}
	for i := range f.Pages {
		if f.Pages[i].Favorite == from {
			f.Pages[i].Favorite = to
		}
	}
}

// DropFavorite clears the favorite of every page that has the entry, as when the entry is deleted.
func (f *File) DropFavorite(name string) { f.RenameFavorite(name, "") }
