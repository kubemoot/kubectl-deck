package routes

import (
	"context"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	clienttesting "k8s.io/client-go/testing"

	"github.com/kubemoot/kubectl-deck/internal/portcheck"

	"github.com/kubemoot/kubectl-deck/internal/discovery"
)

const (
	nsTenant  = "tenant"
	verGrantV = "gateway.networking.k8s.io/v1"
	verGrantB = "gateway.networking.k8s.io/v1beta1"
	nameAll   = ""
)

// crossRoute is an accepted HTTPRoute of the tenant namespace that sends to the Service of the monitoring one.
func crossRoute(status map[string]any) *unstructured.Unstructured {
	u := httpRoute(nsTenant, "cross", hosts(hostGrafana), "", svcGrafana)
	rules, _, _ := unstructured.NestedSlice(u.Object, keySpec, keyRules)
	asMap(asList(asMap(rules[0])["backendRefs"])[0])[keyNamespace] = nsMon
	_ = unstructured.SetNestedSlice(u.Object, rules, keySpec, keyRules)
	u.Object["status"] = status
	return u
}

func grant(version, namespace, fromNamespace, fromKind, toKind, toName string) *unstructured.Unstructured {
	to := map[string]any{"group": "", "kind": toKind}
	if toName != nameAll {
		to[keyName] = toName
	}
	return object(version, "ReferenceGrant", namespace, "allow", map[string]any{
		"from": []any{map[string]any{"group": gatewayGroup, "kind": fromKind, keyNamespace: fromNamespace}},
		"to":   []any{to},
	}, nil)
}

func goodGrant(version string) *unstructured.Unstructured {
	return grant(version, nsMon, nsTenant, "HTTPRoute", kindService, svcGrafana)
}

func theRoute(t *testing.T, objs ...runtime.Object) Result {
	t.Helper()
	got := finder(t, dynamicOf(objs...)).Find(context.Background(), query())
	if len(got) != 1 {
		t.Fatalf("got %v", kinds(got))
	}
	return got[0]
}

func TestAnHTTPRouteCountsOnlyWhenAGatewayAcceptedIt(t *testing.T) {
	ok := acceptedStatus(condTrue, condTrue)
	for name, c := range map[string]struct {
		status map[string]any
		want   string
	}{
		"accepted":               {ok, ""},
		"not accepted":           {acceptedStatus(condFalse, condTrue), RejectNotAccepted},
		"unresolved refs":        {acceptedStatus(condTrue, condFalse), RejectNotAccepted},
		"no status":              {nil, RejectNotAccepted},
		"a second parent is":     {map[string]any{"parents": append(asList(acceptedStatus(condFalse, condTrue)["parents"]), asList(ok["parents"])...)}, ""},
		"split over two parents": {map[string]any{"parents": append(asList(acceptedStatus(condFalse, condTrue)["parents"]), asList(acceptedStatus(condTrue, condFalse)["parents"])...)}, RejectNotAccepted},
	} {
		u := httpRoute(nsMon, "r", hosts(hostGrafana), "", svcGrafana)
		u.Object["status"] = c.status
		if got := theRoute(t, u); got.Rejected != c.want {
			t.Errorf("%s: rejected %q, want %q", name, got.Rejected, c.want)
		}
	}
}

func TestARouteOfAnotherNamespaceNeedsAReferenceGrant(t *testing.T) {
	ok := acceptedStatus(condTrue, condTrue)
	for name, c := range map[string]struct {
		grants []runtime.Object
		want   string
	}{
		"no grant":            {nil, RejectNoGrant},
		"grant":               {[]runtime.Object{goodGrant(verGrantV)}, ""},
		"any service":         {[]runtime.Object{grant(verGrantV, nsMon, nsTenant, "HTTPRoute", kindService, nameAll)}, ""},
		"another service":     {[]runtime.Object{grant(verGrantV, nsMon, nsTenant, "HTTPRoute", kindService, "loki")}, RejectNoGrant},
		"another namespace":   {[]runtime.Object{grant(verGrantV, nsMon, "other", "HTTPRoute", kindService, svcGrafana)}, RejectNoGrant},
		"another from kind":   {[]runtime.Object{grant(verGrantV, nsMon, nsTenant, "GRPCRoute", kindService, svcGrafana)}, RejectNoGrant},
		"another to kind":     {[]runtime.Object{grant(verGrantV, nsMon, nsTenant, "HTTPRoute", "Secret", svcGrafana)}, RejectNoGrant},
		"grant in the tenant": {[]runtime.Object{grant(verGrantV, nsTenant, nsTenant, "HTTPRoute", kindService, svcGrafana)}, RejectNoGrant},
	} {
		got := theRoute(t, append(c.grants, crossRoute(ok))...)
		if got.Rejected != c.want {
			t.Errorf("%s: rejected %q, want %q", name, got.Rejected, c.want)
		}
	}
}

func TestGrantsThatCannotBeListedAllowNothing(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		want string
	}{
		"forbidden":  {forbidden("referencegrants"), discovery.WhyGrantsRefused},
		"not served": {apierrors.NewNotFound(schema.GroupResource{Resource: "referencegrants"}, ""), RejectNoGrant},
	} {
		dyn := dynamicOf(crossRoute(acceptedStatus(condTrue, condTrue)), goodGrant(verGrantV))
		denyList(dyn, "referencegrants", c.err)
		got := finder(t, dyn).Find(context.Background(), query())
		if len(got) != 1 || got[0].Rejected != c.want || !strings.Contains(strings.Join(got[0].Facts, " "), "cannot list the ReferenceGrants") {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// A cluster that does not serve v1 is read at v1beta1.
func TestGrantsAreReadAtV1beta1WhenV1IsNotServed(t *testing.T) {
	dyn := dynamicOf(crossRoute(acceptedStatus(condTrue, condTrue)), goodGrant(verGrantB))
	dyn.PrependReactor(fakeVerb, "referencegrants", func(a clienttesting.Action) (bool, runtime.Object, error) {
		if a.GetResource().Version == "v1" {
			return true, nil, apierrors.NewNotFound(schema.GroupResource{Resource: "referencegrants"}, "")
		}
		return false, nil, nil
	})
	if got := finder(t, dyn).Find(context.Background(), query()); len(got) != 1 || got[0].Rejected != "" {
		t.Fatalf("%+v", got)
	}
}

func TestAnIngressElsewhereAndAVirtualServiceElsewhere(t *testing.T) {
	ing := ingress("ing", hostGrafana, "/", svcGrafana, "")
	ing.SetNamespace(nsTenant)
	if got := finder(t, dynamicOf(ing)).Find(context.Background(), query()); len(got) != 0 {
		t.Errorf("an Ingress of another namespace names another Service: %+v", got)
	}
	vs := virtualService("vs", hosts(hostGrafana), svcGrafana+"."+nsMon)
	vs.SetNamespace(nsTenant)
	if got := theRoute(t, vs); got.Rejected != RejectElsewhere {
		t.Errorf("%+v", got)
	}
}

func TestARejectedRouteIsNeverWorkingAndSaysWhy(t *testing.T) {
	r := theRoute(t, crossRoute(acceptedStatus(condTrue, condTrue)))
	res := Checker{}.Check(context.Background(), r.Route, nil)
	if res.Working || res.Skipped || res.State() != "not used (no ReferenceGrant)" || !strings.Contains(strings.Join(res.Notes, " "), "no ReferenceGrant in namespace "+nsMon) {
		t.Errorf("%+v %q", res, res.State())
	}
}

func TestARouteThatAsksForALoginIsWorking(t *testing.T) {
	r := theRoute(t, httpRoute(nsMon, "r", hosts(hostGrafana), "", svcGrafana))
	look := &portcheck.Public{Report: portcheck.Report{Page: true, Line: "HTTP 401 in 1 ms, asks for a login"}, Status: 401, Challenge: true}
	res := Checker{}.Check(context.Background(), r.Route, look)
	if !res.Working || res.State() != StateWalled {
		t.Errorf("%+v %q", res, res.State())
	}
}
