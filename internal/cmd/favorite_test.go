package cmd

import (
	"os"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

func favoriteHarness(t *testing.T, settings string) *harness {
	t.Helper()
	h := newHarness(t, append(sample(), entry.Entry{Name: "Wiki", Kind: entry.KindURL, URL: "https://wiki.example", Source: entry.SourceFile, Group: "Docs"})...)
	if err := os.WriteFile(h.cfg, []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	return h
}

func TestTheControllerSetsReplacesAndClearsTheFavoriteOfAPage(t *testing.T) {
	h := favoriteHarness(t, pagesFile)
	ctl := editController(t, h, func(string) string { return "" })
	grafana, proxmox := rowIndex(t, ctl, "Grafana"), rowIndex(t, ctl, "Proxmox")
	if now, err := ctl.ToggleFavorite(0, grafana); err != nil || now != "Grafana" || ctl.Favorite(0) != "Grafana" {
		t.Fatalf("set: %q %v", now, err)
	}
	if now, _ := ctl.ToggleFavorite(0, proxmox); now != "Proxmox" || ctl.Favorite(0) != "Proxmox" {
		t.Fatalf("replace: %q", now)
	}
	if now, _ := ctl.ToggleFavorite(0, proxmox); now != "" || ctl.Favorite(0) != "" {
		t.Fatalf("clear: %q", now)
	}
}

func TestTheControllerRefusesAFavoriteOnANoSuchPageOrEntry(t *testing.T) {
	h := favoriteHarness(t, pagesFile)
	ctl := editController(t, h, func(string) string { return "" })
	if ctl.Favorite(9) != "" {
		t.Fatal("no such page")
	}
	if _, err := ctl.ToggleFavorite(9, rowIndex(t, ctl, "Grafana")); err == nil {
		t.Fatal("no such page to mark")
	}
	if _, err := ctl.ToggleFavorite(0, 99); err == nil {
		t.Fatal("no such entry to mark")
	}
}

func TestTheAllTabsFavoriteIsStoredAtTheTopOfTheFile(t *testing.T) {
	h := favoriteHarness(t, pagesFile)
	ctl := editController(t, h, func(string) string { return "" })
	if _, err := ctl.ToggleFavorite(2, rowIndex(t, ctl, "Wiki")); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(h.cfg)
	if !strings.Contains(string(data), `"favorite": "Wiki"`) && !strings.Contains(string(data), `"favorite":"Wiki"`) {
		t.Fatalf("%s", data)
	}
	if ctl.Favorite(2) != "Wiki" || ctl.Favorite(0) != "" {
		t.Fatalf("all=%q mon=%q", ctl.Favorite(2), ctl.Favorite(0))
	}
}

func rowIndex(t *testing.T, ctl *controller, name string) int {
	t.Helper()
	for i, r := range ctl.Rows() {
		if r.Name == name {
			return i
		}
	}
	t.Fatalf("no row %s", name)
	return -1
}

func TestOpenFavoriteOpensThePagesFavorite(t *testing.T) {
	h := favoriteHarness(t, `{"pages":[{"name":"Mon","groups":["Monitoring"]},{"name":"Docs","groups":["Docs"],"favorite":"Wiki"}],"favorite":"Proxmox"}`)
	if err := h.run(t, "open", "--favorite", "--page", "Docs"); err != nil {
		t.Fatal(err)
	}
	if len(h.br.opened) != 1 || h.br.opened[0] != "https://wiki.example" {
		t.Fatalf("%v", h.br.opened)
	}
	h.br.opened = nil
	if err := h.run(t, "open", "--favorite", "--page", "All"); err != nil {
		t.Fatal(err)
	}
	if len(h.br.opened) != 1 || h.br.opened[0] != "https://pve.example:8006" {
		t.Fatalf("the All tab's favorite: %v", h.br.opened)
	}
}

func TestOpenFavoriteWithNoPageUsesTheFirstPage(t *testing.T) {
	h := favoriteHarness(t, `{"pages":[{"name":"Docs","groups":["Docs"],"favorite":"Wiki"}]}`)
	if err := h.run(t, "open", "--favorite"); err != nil || len(h.br.opened) != 1 {
		t.Fatalf("%v %v", err, h.br.opened)
	}
}

func TestOpenFavoriteSaysWhyItCannot(t *testing.T) {
	h := favoriteHarness(t, `{"pages":[{"name":"Mon","groups":["Monitoring"]},{"name":"Docs","groups":["Docs"],"favorite":"Gone"},{"name":"Hid","groups":["Docs"],"favorite":"Proxmox"}]}`)
	for _, c := range []struct{ args, want string }{
		{"--page Mon", "no favorite on the page Mon"},
		{"--page Docs", "the favorite, Gone, isn't on the page Docs right now"},
		{"--page Hid", "the favorite, Proxmox, isn't on the page Hid right now"},
		{"--page Nope", "no page called"},
	} {
		err := h.run(t, append([]string{"open", "--favorite"}, strings.Fields(c.args)...)...)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.args, err)
		}
	}
	if len(h.br.opened) != 0 {
		t.Fatalf("nothing opened: %v", h.br.opened)
	}
	if err := h.run(t, "open", "--favorite", "Wiki"); err == nil || !strings.Contains(err.Error(), "takes no entry name") {
		t.Fatalf("%v", err)
	}
	if err := h.run(t, "open"); err == nil {
		t.Fatal("a name is needed without --favorite")
	}
}
