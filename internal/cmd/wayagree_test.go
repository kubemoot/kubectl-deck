package cmd

import (
	"context"
	"os"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/diagnose"
	"github.com/kubemoot/kubectl-deck/internal/entry"
)

// wayState is one state the menu and doctor are asked in.
type wayState struct {
	via          string
	header       bool
	settings     string
	forwardAsked bool
	production   bool
	want         string
}

const (
	checkedSettings    = `{"settings":{"checkLinks":"all"}}`
	uncheckedSettings  = `{"settings":{"checkLinks":"off"}}`
	productionSettings = `{"settings":{"checkLinks":"all"},"contexts":{"prod\u001b[2J":{"production":true}}}`
	productionNoChecks = `{"settings":{"checkLinks":"off"},"contexts":{"prod\u001b[2J":{"production":true}}}`
	noWay              = "refused"
)

func TestTheMenuAndDoctorChooseTheSameWay(t *testing.T) {
	for name, s := range map[string]wayState{
		"a route":                     {settings: checkedSettings, want: diagnose.WayRoute},
		"routes disabled":             {settings: uncheckedSettings, want: diagnose.WayForward},
		"via proxy":                   {via: entry.ViaProxy, settings: checkedSettings, want: diagnose.WayProxy},
		"header login":                {header: true, settings: checkedSettings, want: diagnose.WayForward},
		"forward asked":               {forwardAsked: true, settings: checkedSettings, want: diagnose.WayForward},
		"production, a route":         {production: true, settings: productionSettings, want: diagnose.WayRoute},
		"production, routes disabled": {production: true, settings: productionNoChecks, want: noWay},
		"production, via proxy":       {production: true, via: entry.ViaProxy, settings: productionSettings, want: noWay},
		"production, header login":    {production: true, header: true, settings: productionSettings, want: diagnose.WayRoute},
		"production, forward asked":   {production: true, forwardAsked: true, settings: productionSettings, want: diagnose.WayForward},
	} {
		menu, doctor := waysOf(t, s)
		if menu != s.want || doctor != s.want {
			t.Errorf("%s: menu %q, doctor %q, want %q", name, menu, doctor, s.want)
		}
	}
}

// waysOf is the way the menu's Enter (p when the forward is asked for) takes in the state, and the way doctor reports.
func waysOf(t *testing.T, state wayState) (menu, doctor string) {
	t.Helper()
	ctx := context.Background()
	e := sample()[0]
	e.Via = state.via
	if state.header {
		e.Login, e.Credential = entry.LoginHeader, grafanaWithLogin().Credential
	}
	h := routeHarness(t, statusCluster(true), e)
	if err := os.WriteFile(h.cfg, []byte(state.settings), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.publicInspect = answered(t)
	s, err := h.app.newSession(ctx, h.errOut)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	m, err := s.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	book := routeBookOf(nil)
	h.app.lookAtRoutes(ctx, m, book, []entry.Entry{e})
	h.app.routeBook = routeBookOf
	h.app.forward = state.forwardAsked

	c := &controller{s: s, m: m, book: book}
	got, _, err := c.way(e, state.forwardAsked)
	facts := diagnose.Facts{Production: s.Production()}
	h.app.routeFacts(ctx, s, m, e, false, &facts)
	if s.Production() != state.production {
		t.Fatalf("production is %v", s.Production())
	}
	return menuWay(got, err), doctorWay(facts, e)
}

func menuWay(got entry.Entry, err error) string {
	switch {
	case err != nil:
		return noWay
	case got.PublicRoute:
		return diagnose.WayRoute
	case got.Via == entry.ViaProxy:
		return diagnose.WayProxy
	}
	return diagnose.WayForward
}

func doctorWay(facts diagnose.Facts, e entry.Entry) string {
	facts.ViaProxy = e.Via == entry.ViaProxy
	r := diagnose.Diagnose(facts)
	if r.Way == diagnose.WayRoute && facts.Taken == nil {
		return noWay
	}
	return r.Way
}
