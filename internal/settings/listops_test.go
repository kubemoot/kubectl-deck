package settings

import (
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestUniqueCopyTakesTheFirstFreeName(t *testing.T) {
	taken := map[string]bool{"a copy": true, "a copy 2": true}
	if got := uniqueCopy("a", taken); got != "a copy 3" {
		t.Errorf("%q", got)
	}
	if got := uniqueCopy("b", taken); got != "b copy" {
		t.Errorf("%q", got)
	}
}

func TestMoveLastAfterAndSwapAtStayInsideTheList(t *testing.T) {
	l := []int{1, 2, 3, 9}
	moveLastAfter(l, 0)
	if !reflect.DeepEqual(l, []int{1, 9, 2, 3}) {
		t.Errorf("%v", l)
	}
	moveLastAfter(l, -1)
	moveLastAfter(l, 3)
	if !reflect.DeepEqual(l, []int{1, 9, 2, 3}) {
		t.Errorf("an unknown place changes nothing: %v", l)
	}
	if swapAt(l, 0, -1) || swapAt(l, 3, 4) || !swapAt(l, 0, 1) || l[0] != 9 {
		t.Errorf("%v", l)
	}
}

func TestAMoveAtTheEndSaysSo(t *testing.T) {
	r, c, csrf := pagesRig(t)
	got := r.post("/pages/move", c, csrf, url.Values{"was": {"Alpha"}, "dir": {"up"}})
	if got.status != http.StatusOK || !strings.Contains(got.text, "already the first") {
		t.Fatalf("%d %s", got.status, got.text)
	}
}
