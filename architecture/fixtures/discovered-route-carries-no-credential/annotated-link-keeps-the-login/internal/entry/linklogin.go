package entry

func (e *Entry) SetAsideLogin(to Behind) {
	to.Credential, to.User = e.Credential, e.User
	e.Behind = &to
	e.User, e.Login, e.LoginHint, e.LoginToken = "", "", "", ""
}
