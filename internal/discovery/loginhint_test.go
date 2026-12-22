package discovery

import (
	"context"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	clienttesting "k8s.io/client-go/testing"
)

func headlampWithContext(t *testing.T, ctxName string) Result {
	t.Helper()
	w := newWorld()
	w.addService("headlamp", "headlamp", lbl(lName, "headlamp"), nil, svcPorts(port("http", 80)))
	w.allowAll(true)
	d := w.build(t)
	d.Catalog, d.Context = true, ctxName
	return d.Discover(context.Background(), nil)
}

func TestTheHeadlampHintNamesTheChartsServiceAccountNamespaceAndContext(t *testing.T) {
	e, ok := byName(headlampWithContext(t, "docker-desktop"), "Headlamp")
	if !ok {
		t.Fatal("Headlamp not found")
	}
	if !strings.Contains(e.LoginHint, "kubectl create token headlamp -n headlamp --context docker-desktop") {
		t.Fatalf("%q", e.LoginHint)
	}
	if e.LoginToken != "headlamp" {
		t.Fatalf("the service account of the chart: %q", e.LoginToken)
	}
}

func TestAHintDropsTheContextFlagWhenTheContextIsNotKnown(t *testing.T) {
	e, _ := byName(headlampWithContext(t, ""), "Headlamp")
	if strings.Contains(e.LoginHint, "--context") || strings.Contains(e.LoginHint, "{") {
		t.Fatalf("%q", e.LoginHint)
	}
}

func TestEveryCatalogCommandHintPinsTheContext(t *testing.T) {
	for i := range catalog {
		h := catalog[i].loginHint
		if strings.Contains(h, "kubectl") && !strings.Contains(h, contextFlag) {
			t.Errorf("%s: a pasted command would run against whatever context the shell is on: %q", catalog[i].name, h)
		}
		if strings.Contains(h, "create token") && strings.Contains(h, "{service}") != (catalog[i].account == "{service}") {
			t.Errorf("%s: the token account and the hint disagree", catalog[i].name)
		}
	}
}

func TestUnauthorizedOnEveryListIsToldOnceInWords(t *testing.T) {
	w := newWorld()
	w.allowAll(true)
	d := w.build(t)
	w.meta.PrependReactor("list", "*", func(clienttesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewUnauthorized("the server has asked for the client to provide credentials")
	})
	res := d.Discover(context.Background(), nil)
	if len(res.Notes) != 1 || !strings.Contains(res.Notes[0], "refused your credentials (Unauthorized)") || !strings.Contains(res.Notes[0], "renew") {
		t.Fatalf("one note, in words: %q", res.Notes)
	}
	if strings.Contains(strings.Join(res.Notes, "\n"), "could not list") {
		t.Fatal("not once per resource")
	}
}
