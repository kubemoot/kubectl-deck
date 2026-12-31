package cmd

// publicLink is the entry as a link to a route that answers; the route carries no login.
func publicLink(e Entry, best Result) Entry {
	link := e
	link.Kind, link.URL = KindURL, best.URL
	link.PublicRoute, link.Credential, link.User, link.Login = true, e.Credential, "", ""
	link.LoginHint, link.LoginToken = "", ""
	return link
}
