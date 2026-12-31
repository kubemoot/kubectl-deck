package settings

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/config"
)

const (
	ctxProd = "prod"
	ctxLab  = "homelab"
)

func TestTheDiscoveryPageMarksAContextAsProduction(t *testing.T) {
	r := newRigIn(t, []string{ctxLab, ctxProd}, ctxProd)
	c, _ := r.signedIn()
	page := r.do("GET", "/discovery", c, nil, nil).text
	if !strings.Contains(page, `name="production" value="prod"`) || strings.Contains(page, `value="prod" checked`) {
		t.Fatalf("no unchecked box for prod")
	}
}

// postProduction posts the discovery form with the boxes and returns the settings.
func postProduction(t *testing.T, r *rig, c *http.Cookie, csrf string, form url.Values) *config.File {
	t.Helper()
	if got := r.post("/settings", c, csrf, form); got.status != http.StatusOK {
		t.Fatalf("%d %s", got.status, got.text)
	}
	f, err := r.store.Load()
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestTheProductionBoxesMarkAndUnmarkOnlyTheContextsTheyShow(t *testing.T) {
	r := newRigIn(t, []string{ctxLab, ctxProd}, ctxProd)
	c, csrf := r.signedIn()
	r.seed(`{"contexts":{"elsewhere":{"production":true}}}`)
	form := url.Values{"cat": {"discovery"}, fieldProductionContext: {ctxLab, ctxProd, "made-up"}, fieldProduction: {ctxProd, "made-up"}}
	f := postProduction(t, r, c, csrf, form)
	if !f.Production(ctxProd) || f.Production(ctxLab) || f.Production("made-up") || !f.Production("elsewhere") {
		t.Fatalf("%s", r.config())
	}
	f = postProduction(t, r, c, csrf, url.Values{"cat": {"discovery"}, fieldProductionContext: {ctxLab, ctxProd}})
	if f.Production(ctxProd) || !f.Production("elsewhere") {
		t.Fatalf("%s", r.config())
	}
}

func TestTheProductionBoxesNeedTheSameGuardAsOtherSettings(t *testing.T) {
	r := newRigIn(t, []string{ctxProd}, ctxProd)
	c, _ := r.signedIn()
	form := url.Values{fieldProductionContext: {ctxProd}, fieldProduction: {ctxProd}}
	if got := r.post("/settings", c, "wrong", form); got.status != http.StatusForbidden {
		t.Fatalf("%d", got.status)
	}
}

func TestOneContextShowsNoProductionBoxWhenThereIsNone(t *testing.T) {
	r := newRig(t)
	c, _ := r.signedIn()
	if page := r.do("GET", "/discovery", c, nil, nil).text; strings.Contains(page, "is production") {
		t.Fatal("no contexts, no boxes")
	}
}
