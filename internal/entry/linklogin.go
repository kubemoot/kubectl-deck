package entry

// Behind is the port-forward an annotation link stands in front of, with the login the annotations name. The link itself
// carries no login: the address is one somebody else wrote. The login is used only through the forward deck makes itself
// to the annotated Service.
type Behind struct {
	Target     string
	RemotePort PortRef
	Path       string
	Host       string
	User       string
	LoginHint  string
	LoginToken string
	Credential *Credential
}

// SetAsideLogin takes every login field off a link entry, and keeps them with the forward to the Service, when there is
// one, which is where they are used. to names the Service and port; a zero value means there is none.
func (e *Entry) SetAsideLogin(to Behind) {
	e.Behind = nil
	if to.Target != "" && to.RemotePort != "" {
		to.User, to.LoginHint, to.LoginToken, to.Credential = e.User, e.LoginHint, e.LoginToken, e.Credential
		e.Behind = &to
	}
	e.Credential, e.User, e.Login, e.LoginHint, e.LoginToken = nil, "", "", "", ""
}

// AnnotationLink says whether the entry is a link to the address an annotation gave. An address the person set in their
// own settings in its place is theirs.
func (e Entry) AnnotationLink() bool {
	return e.Kind == KindURL && e.AnnotatedURL != "" && e.URL == e.AnnotatedURL
}

// Forwarded is the port-forward of an annotation link that has a login, and whether there is one. A login the person set
// for the entry wins over the annotation's.
func (e Entry) Forwarded() (Entry, bool) {
	b := e.Behind
	if b == nil || !e.AnnotationLink() || e.Disabled != "" {
		return e, false
	}
	out := e
	out.Kind, out.Target, out.RemotePort, out.Path, out.Host = KindForward, b.Target, b.RemotePort, b.Path, b.Host
	out.URL, out.AnnotatedURL, out.Behind = "", "", nil
	if out.Credential == nil {
		out.Credential, out.User, out.LoginHint, out.LoginToken = b.Credential, b.User, b.LoginHint, b.LoginToken
	}
	return out, out.HasCredential()
}
