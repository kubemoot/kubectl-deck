package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/keys"
	"github.com/kubemoot/kubectl-deck/internal/menu"
)

const (
	shopNS          = "shop"
	offerWords      = "No dashboards found. Press . to show all HTTP Services in shop."
	webService      = "storefront"
	openServiceLine = "open svc/storefront -n shop"
)

// serviceCtl is a controller that can show the Services of a namespace.
type serviceCtl struct {
	*fakeCtl
	namespace string
	viewing   bool
	found     []menu.Row
	fail      error
	ran       []string
}

func (c *serviceCtl) ServicesNamespace() string { return c.namespace }
func (c *serviceCtl) ShowingServices() bool     { return c.viewing }

func (c *serviceCtl) ToggleServices(context.Context) (Result, error) {
	if c.fail != nil {
		return Result{}, c.fail
	}
	c.viewing = !c.viewing
	return Result{Message: "toggled"}, nil
}

func (c *serviceCtl) Rows() []menu.Row {
	if c.viewing {
		return c.found
	}
	return c.fakeCtl.Rows()
}

func (c *serviceCtl) ServiceLine(i int, forward bool) (string, error) {
	line := "open svc/" + c.found[i].Name + " -n " + c.namespace
	if forward {
		line += " --forward"
	}
	return line, nil
}

func (c *serviceCtl) RunCommand(_ context.Context, line string) CommandOutput {
	c.ran = append(c.ran, line)
	return CommandOutput{Lines: []string{"opened"}}
}

func (c *serviceCtl) AnnotateLine(int) (string, error) { return "", nil }

func serviceModel(c *serviceCtl) Model {
	if c.fakeCtl == nil {
		c.fakeCtl = &fakeCtl{changes: make(chan struct{}, 1), noNotes: true}
	}
	return sized(New(context.Background(), c), 100, 24)
}

// tapKey sends a key and runs the command it gives back, once.
func tapKey(t *testing.T, m Model, k string) Model {
	t.Helper()
	next, cmd := m.Update(key(k))
	m = next.(Model)
	if cmd == nil {
		return m
	}
	return finish(t, m, cmd)
}

func flatView(m Model) string { return strings.Join(strings.Fields(viewText(m)), " ") }

func found(names ...string) []menu.Row {
	var rows []menu.Row
	for _, n := range names {
		rows = append(rows, menu.Row{Name: n, Kind: kindForward, Openable: true})
	}
	return rows
}

func TestAnEmptyMenuOffersTheServicesAndTheKeyTogglesThem(t *testing.T) {
	c := &serviceCtl{namespace: shopNS, found: found(webService)}
	m := serviceModel(c)
	if out := flatView(m); !strings.Contains(out, offerWords) || !strings.Contains(out, "Add an entry in settings") {
		t.Fatal(out)
	}
	m = tapKey(t, m, keys.AllServices)
	if out := flatView(m); !strings.Contains(out, webService) || strings.Contains(out, offerWords) {
		t.Fatal(out)
	}
	m = tapKey(t, m, keys.AllServices)
	if out := flatView(m); c.viewing || !strings.Contains(out, offerWords) {
		t.Fatal(out)
	}
}

func TestTheOfferKeepsWhatDiscoverySaid(t *testing.T) {
	c := &serviceCtl{namespace: shopNS, fakeCtl: &fakeCtl{changes: make(chan struct{}, 1), notes: []string{"you cannot list Services across all namespaces"}}}
	out := flatView(serviceModel(c))
	if !strings.Contains(out, offerWords) || !strings.Contains(out, "You cannot list Services") {
		t.Fatal(out)
	}
}

func TestAViewWithNoServicesSaysHowToGoBack(t *testing.T) {
	c := &serviceCtl{namespace: shopNS}
	m := tapKey(t, serviceModel(c), keys.AllServices)
	if out := flatView(m); !strings.Contains(out, "No HTTP Services in shop. Press . to go back to the menu.") {
		t.Fatal(out)
	}
}

func TestARefusalToListIsShownAndTheMenuStays(t *testing.T) {
	c := &serviceCtl{namespace: shopNS, fail: errors.New("cannot list services in namespace shop: forbidden")}
	m := tapKey(t, serviceModel(c), keys.AllServices)
	if m.message != errorPrefix+"cannot list services in namespace shop: forbidden" || m.busy || c.viewing {
		t.Fatalf("%q %v", m.message, m.busy)
	}
}

func TestWithoutAClusterTheKeySaysSoAndNothingIsOffered(t *testing.T) {
	c := &serviceCtl{}
	m := serviceModel(c)
	if strings.Contains(flatView(m), "HTTP Services") {
		t.Fatal(flatView(m))
	}
	if m = tapKey(t, m, keys.AllServices); !strings.Contains(m.message, "cannot be listed") {
		t.Fatal(m.message)
	}
}

func TestEnterAndPOnAServiceRunTheOpenCommand(t *testing.T) {
	c := &serviceCtl{namespace: shopNS, found: found(webService)}
	m := tapKey(t, serviceModel(c), keys.AllServices)
	m = tapKey(t, m, keyEnter)
	m = tapKey(t, m, keyEsc)
	tapKey(t, m, keys.PortFwd)
	if len(c.ran) != 2 || c.ran[0] != openServiceLine || c.ran[1] != openServiceLine+" --forward" || len(c.opened) != 0 {
		t.Fatalf("%q %v", c.ran, c.opened)
	}
}

func TestKeysThatSaveDoNothingOnAServiceRow(t *testing.T) {
	c := &serviceCtl{namespace: shopNS, found: found(webService)}
	m := tapKey(t, serviceModel(c), keys.AllServices)
	for _, k := range []string{keys.Hide, keys.Delete, keys.MarkFav, keys.MoveGroup, keys.Credential, keys.Duplicate, "J", "K"} {
		if m = tapKey(t, m, k); m.message != servicesUnsaved || m.picker != nil || m.pendingDel {
			t.Errorf("%q: %q", k, m.message)
		}
	}
	if len(c.hidden)+len(c.moved)+len(c.credentialFor)+len(c.toGroup) != 0 {
		t.Fatal("a row of the view was saved")
	}
}
