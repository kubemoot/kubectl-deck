package settings

import (
	"net/http"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

func TestAForwardFormSavesWhenTheForwardStarts(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	if got := r.post(savePath, c, csrf, forwardForm(map[string]string{fieldStart: entry.StartOnFirstUse})); got.status != http.StatusOK {
		t.Fatalf("%d %s", got.status, got.text)
	}
	if cfg := r.config(); !strings.Contains(cfg, `"start": "on-first-use"`) {
		t.Errorf("the file does not hold the start:\n%s", cfg)
	}
}

func TestAStartThatIsNotOfferedIsRefused(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	got := r.post(savePath, c, csrf, forwardForm(map[string]string{fieldStart: "later"}))
	if strings.Contains(r.config(), `"later"`) {
		t.Fatalf("%d saved:\n%s", got.status, r.config())
	}
}
