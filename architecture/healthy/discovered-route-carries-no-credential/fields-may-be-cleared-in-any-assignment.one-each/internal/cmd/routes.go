package cmd

// publicLink is the entry as a link to a route that answers; the route carries no login.
func publicLink(e Entry, best Result) Entry {
	link := e
	link.Kind, link.URL = KindURL, best.URL
	link.LoginToken = ""
	link.Credential = nil
	link.User = ""
	link.LoginHint = ""
	link.Login = ""
	link.PublicRoute = true
	return link
}
