package entry

// The ways an entry's login reaches the application.
const (
	// LoginClipboard copies the credential, for the person to paste into the login form. It is the default.
	LoginClipboard = "clipboard"
	// LoginHeader has deck add the credential to each request as an Authorization header, through a local proxy in front
	// of the port-forward, so nothing is copied.
	LoginHeader = "header"
)

// Logins are the choices the settings page offers for Login: empty is the clipboard.
var Logins = []string{"", LoginClipboard, LoginHeader}

// ValidLogin says whether a login setting is one deck knows: empty, LoginClipboard or LoginHeader.
func ValidLogin(v string) bool { return v == "" || v == LoginClipboard || v == LoginHeader }

// HasCredential says whether the entry names a place to read a login from.
func (e Entry) HasCredential() bool {
	return e.Credential != nil && e.Credential.Source != "" && e.Credential.Source != CredNone
}

// HeaderLogin says whether the entry asks for its credential to be sent as a header and names one to send.
func (e Entry) HeaderLogin() bool { return e.Login == LoginHeader && e.HasCredential() }
