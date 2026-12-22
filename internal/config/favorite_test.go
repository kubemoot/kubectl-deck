package config

import (
	"encoding/json"
	"testing"
)

func favoriteFile() *File {
	return &File{Pages: []Page{{Name: "Kubernetes", Groups: []string{"k"}}, {Name: "Lab", Groups: []string{"l"}}}}
}

func TestSettingAFavoriteReplacesTheOldOneAndTogglingClearsIt(t *testing.T) {
	f := favoriteFile()
	if now, ok := f.ToggleFavorite("Kubernetes", "Grafana"); !ok || now != "Grafana" || f.FavoriteOf("Kubernetes") != "Grafana" {
		t.Fatalf("set: %q %v", now, ok)
	}
	if now, _ := f.ToggleFavorite("Kubernetes", "Argo"); now != "Argo" || f.FavoriteOf("Kubernetes") != "Argo" {
		t.Fatalf("a new favorite replaces the old one: %q", now)
	}
	if now, _ := f.ToggleFavorite("Kubernetes", "Argo"); now != "" || f.FavoriteOf("Kubernetes") != "" {
		t.Fatalf("marking the favorite again clears it: %q", now)
	}
	if f.FavoriteOf("Lab") != "" {
		t.Fatal("another page is untouched")
	}
}

func TestTheAllTabKeepsItsFavoriteAtTheTopOfTheFile(t *testing.T) {
	f := favoriteFile()
	if _, ok := f.ToggleFavorite(AllName, "Router"); !ok || f.Favorite != "Router" || f.FavoriteOf("all") != "Router" {
		t.Fatalf("%+v", f)
	}
	f.Pages[0].Favorite = "Grafana"
	if f.FavoriteOf("Kubernetes") != "Grafana" || f.FavoriteOf(AllName) != "Router" {
		t.Fatal("each page has its own")
	}
	out, _ := json.Marshal(f)
	if string(out) == "" || !json.Valid(out) {
		t.Fatal("the file writes")
	}
}

func TestAnUnknownPageTakesNoFavorite(t *testing.T) {
	f := favoriteFile()
	if _, ok := f.ToggleFavorite("Nope", "x"); ok || f.SetFavorite("Nope", "x") {
		t.Fatal("no such page")
	}
}

func TestRenamingAnEntryCarriesTheFavoriteAndDeletingClearsIt(t *testing.T) {
	f := favoriteFile()
	f.Favorite = "Grafana"
	f.Pages[0].Favorite = "Grafana"
	f.Pages[1].Favorite = "Other"
	f.RenameFavorite("Grafana", "Grafana 2")
	if f.Favorite != "Grafana 2" || f.Pages[0].Favorite != "Grafana 2" || f.Pages[1].Favorite != "Other" {
		t.Fatalf("%+v", f)
	}
	f.DropFavorite("Grafana 2")
	if f.Favorite != "" || f.Pages[0].Favorite != "" || f.Pages[1].Favorite != "Other" {
		t.Fatalf("%+v", f)
	}
	f.RenameFavorite("", "x")
	f.RenameFavorite("Other", "Other")
	if f.Pages[1].Favorite != "Other" {
		t.Fatal("a rename to the same name, or from nothing, changes nothing")
	}
}

func TestTheSchemaTakesAFavoriteOnAPageAndOnTheFile(t *testing.T) {
	ok := `{"favorite":"Router","pages":[{"name":"K","groups":["g"],"favorite":"Grafana"}]}`
	if err := Validate([]byte(ok)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`{"favorite":""}`, `{"favorite":3}`, `{"pages":[{"name":"K","groups":["g"],"favorite":""}]}`, "{\"favorite\":\"a\\u0007b\"}"} {
		if Validate([]byte(bad)) == nil {
			t.Errorf("%s is refused", bad)
		}
	}
}
