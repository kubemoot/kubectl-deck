package cmd

import (
	"fmt"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/tui"
)

// offerKey is the name an entry's override and its remembered no go by.
func offerKey(e entry.Entry) string {
	if e.Key != "" {
		return e.Key
	}
	return e.Name
}

// offerable says whether the entry is one the text UI asks about before opening: it comes from the catalog, it has no
// login set, and the catalog names the service account that signs in.
func offerable(e entry.Entry) bool {
	if e.Disabled != "" || e.Source == entry.SourceFile || e.LoginToken == "" {
		return false
	}
	// "none" is a choice the person or an annotation made, not an absence: it is never offered again.
	return e.Credential == nil || e.Credential.Source == ""
}

// LoginOffer is the question asked once, the first time a catalog entry with no login is opened. y saves a token
// credential for the chart's service account, for this context only, in the person's settings; n opens with no copy and
// is remembered in the state for this entry and context. It is asked in the terminal and never by the settings page.
func (c *controller) LoginOffer(i int) (tui.Event, bool) {
	e, err := c.at(i)
	if err != nil || !offerable(e) {
		return tui.Event{}, false
	}
	kubeContext := c.s.Current().Context
	if c.s.Store.LoginDeclined(kubeContext, offerKey(e)) {
		return tui.Event{}, false
	}
	cred := entry.Credential{Source: entry.CredToken, Namespace: e.Namespace, ServiceAccount: e.LoginToken}
	return tui.Event{
		Title: "Sign in to " + sanitize.Line(e.Name),
		Prompt: fmt.Sprintf("%s asks for a token. Use the %s service account (%s namespace, %s) for it from now on? y/n",
			sanitize.Line(e.Name), sanitize.Line(e.LoginToken), sanitize.Line(e.Namespace), sanitize.Line(kubeContext)),
		Yes: "Use it", No: "Open without a login", OpenName: e.Name,
		Answer: func(yes bool) string { return c.answerLogin(e, kubeContext, cred, yes) },
	}, true
}

// answerLogin carries out the answer. The yes is the person's only way, besides the c key, to put a credential on a
// catalog entry, and it lands in their settings.
func (c *controller) answerLogin(e entry.Entry, kubeContext string, cred entry.Credential, yes bool) string {
	if !yes {
		if err := c.s.Store.DeclineLogin(kubeContext, offerKey(e)); err != nil {
			return "Opening without a login. deck could not remember the answer: " + sanitize.Line(err.Error())
		}
		return "Opening without a login. Press c on " + sanitize.Line(e.Name) + " to set one."
	}
	if err := c.s.Store.SetLoginCredential(offerKey(e), kubeContext, cred); err != nil {
		return "error: the login was not saved: " + sanitize.Line(err.Error())
	}
	if err := c.reload(); err != nil {
		return "error: the login was saved, but the menu could not be reloaded: " + sanitize.Line(err.Error())
	}
	return "Saved a token login for " + sanitize.Line(e.Name) + " in " + sanitize.Line(kubeContext)
}
