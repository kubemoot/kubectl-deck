package discovery

func common(o object, a *app) entry {
	e := entry{Name: o.name}
	e.Credential, e.Refused = credentialFrom(o)
	if a != nil {
		e.LoginHint = fillHint(a.loginHint, o)
		e.Credential = a.credentialFor(o)
	}
	return e
}
