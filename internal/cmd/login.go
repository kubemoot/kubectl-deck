package cmd

import (
	"fmt"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

// loginUsage is the help of --login.
const loginUsage = "how the entry's credential reaches the application: clipboard (copied for you to paste, the default) or header (deck adds it to each request through a local proxy in front of the port-forward)"

// checkLogin refuses a --login that is neither of the two ways, before anything is read from the cluster.
func (a *app) checkLogin() error {
	if entry.ValidLogin(a.login) {
		return nil
	}
	return fmt.Errorf("--login is %s or %s, not %q", entry.LoginClipboard, entry.LoginHeader, a.login)
}

// applyLogin puts the way the person asked for on the entry to open, and on the entries of its candidate ports. An entry
// with no forward or no credential is opened as it is: the line about the login says what happened.
func (a *app) applyLogin(plan *openPlan) {
	if a.login == "" {
		return
	}
	plan.e.Login = a.login
	if plan.choices != nil {
		plan.choices.Entry.Login = a.login
	}
}
