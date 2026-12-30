package auth

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/credential"
	"github.com/kubemoot/kubectl-deck/internal/entry"
)

// authorization is the request header a header login sets.
const authorization = "Authorization"

// Why a credential cannot be sent as a header, for the line that says it was copied.
const (
	noUser     = "the entry names no user, and only a token or a user with a password can be sent"
	colonUser  = "the user name holds a colon, which Basic authentication cannot carry"
	badToken   = "the token holds characters a header cannot carry"
	notAsField = "; not sent as a header: "
)

// Header is an Authorization header value, held so that no way of printing it shows it.
type Header struct{ value credential.Secret }

// Format implements fmt.Formatter: fmt does not ask an unexported field to redact itself, so Header does.
func (h Header) Format(f fmt.State, verb rune) { h.value.Format(f, verb) }

// Apply puts the value on a request's headers, replacing what is there.
func (h Header) Apply(to http.Header) { to.Set(authorization, h.value.Reveal()) }

// AsHeader reads the credential the clipboard would copy and hands it over as a header. A credential that cannot be one
// is copied instead, and the hint says why.
type AsHeader struct{ Clipboard Clipboard }

var _ Authenticator = AsHeader{}

// Prepare reads the credential with the person's own access.
func (a AsHeader) Prepare(ctx context.Context, e entry.Entry) (Result, error) {
	if why := refusedForm(e); why != "" {
		res, err := a.Clipboard.Prepare(ctx, e)
		return NotAsHeader(res, why), err
	}
	secret, err := a.Clipboard.Resolver.Resolve(ctx, *e.Credential, e.Namespace)
	if err != nil {
		return Result{}, err
	}
	value, hint := headerValue(e, secret)
	if value == "" {
		res, err := a.Clipboard.put(ctx, e, secret)
		return NotAsHeader(res, badToken), err
	}
	return Result{Hint: hint, Header: &Header{value: credential.NewSecret(value)}}, nil
}

// NotAsHeader adds to a hint why the credential was not sent as a header.
func NotAsHeader(res Result, why string) Result {
	if res.Hint != "" {
		res.Hint += notAsField + why
	}
	return res
}

// refusedForm says why the form the entry's credential takes cannot be a header, before it is read; "" when it can.
func refusedForm(e entry.Entry) string {
	switch {
	case e.Credential.Source == entry.CredToken:
		return ""
	case e.User == "":
		return noUser
	case strings.Contains(e.User, ":"):
		return colonUser
	}
	return ""
}

// headerValue is the header of the credential with the words for it: a token is a Bearer token, anything else is the
// password of the entry's user. A token that a header cannot carry gives "".
func headerValue(e entry.Entry, secret credential.Secret) (value, hint string) {
	if e.Credential.Source != entry.CredToken {
		pair := base64.StdEncoding.EncodeToString([]byte(e.User + ":" + secret.Reveal()))
		return "Basic " + pair, "password for " + e.User + " sent by deck as a header; nothing copied"
	}
	if strings.IndexFunc(secret.Reveal(), func(r rune) bool { return r <= ' ' || r > '~' }) >= 0 {
		return "", ""
	}
	return "Bearer " + secret.Reveal(), "token sent by deck as a header; nothing copied"
}
