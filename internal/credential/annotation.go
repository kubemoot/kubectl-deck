package credential

import (
	"errors"
	"fmt"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

// The forms an annotation may use.
const (
	prefixSecret = "secret:"
	prefixToken  = "token:"
	noneForm     = "none"
	maxNameLen   = 253
)

// ErrRefused marks a credential an annotation is not allowed to name.
var ErrRefused = errors.New("refused")

// ParseAnnotation reads the value of the deck.kubemoot.org/credential annotation. Anything an
// annotation names must stay in the namespace of the object it is on, so the forms are
// secret:<name>/<key>, token:<serviceaccount> and none. A namespace, a command, an environment
// variable or a kubeconfig token cannot be named from the cluster; they can be named only in the
// person's own settings file. The error says why, for the menu to show.
func ParseAnnotation(objectNamespace, value string) (*entry.Credential, error) {
	switch {
	case value == noneForm:
		return &entry.Credential{Source: entry.CredNone}, nil
	case strings.HasPrefix(value, prefixSecret):
		return parseSecret(objectNamespace, strings.TrimPrefix(value, prefixSecret))
	case strings.HasPrefix(value, prefixToken):
		return parseToken(objectNamespace, strings.TrimPrefix(value, prefixToken))
	default:
		return nil, refuse("an annotation may name only secret:<name>/<key>, token:<serviceaccount> or none; other sources are set in the local settings file")
	}
}

func parseSecret(ns, rest string) (*entry.Credential, error) {
	name, key, ok := strings.Cut(rest, "/")
	if !ok {
		return nil, refuse("secret: needs <name>/<key>")
	}
	if strings.Contains(key, "/") {
		return nil, refuse("a credential from an annotation can name only a Secret in the object's own namespace; secret:<name>/<key> has no namespace part")
	}
	if !validName(name) {
		return nil, refuse("the Secret name is not a valid lowercase Kubernetes name")
	}
	if !validKey(key) {
		return nil, refuse("the Secret key is empty or has characters a key cannot have")
	}
	return &entry.Credential{Source: entry.CredSecret, Namespace: ns, Name: name, Key: key}, nil
}

func parseToken(ns, name string) (*entry.Credential, error) {
	if strings.Contains(name, "/") || strings.Contains(name, ":") {
		return nil, refuse("a credential from an annotation can name only a ServiceAccount in the object's own namespace")
	}
	if !validName(name) {
		return nil, refuse("the ServiceAccount name is not a valid lowercase Kubernetes name")
	}
	return &entry.Credential{Source: entry.CredToken, Namespace: ns, ServiceAccount: name, TTL: entry.DefaultTokenTTL}, nil
}

func refuse(why string) error { return fmt.Errorf("%w: %s", ErrRefused, why) }

// validName accepts a lowercase RFC 1123 subdomain, checked character by character.
func validName(s string) bool {
	if s == "" || len(s) > maxNameLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		edge := i == 0 || i == len(s)-1
		if !nameByte(s[i], edge) {
			return false
		}
	}
	return true
}

func nameByte(c byte, edge bool) bool {
	if isLower(c) || isDigit(c) {
		return true
	}
	return (c == '-' || c == '.') && !edge
}

// validKey accepts the characters a Secret key can have: letters, digits, dash, underscore, dot.
func validKey(s string) bool {
	if s == "" || len(s) > maxNameLen || s == "." || s == ".." {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !keyByte(s[i]) {
			return false
		}
	}
	return true
}

func keyByte(c byte) bool {
	return isLower(c) || isDigit(c) || (c >= 'A' && c <= 'Z') || c == '-' || c == '_' || c == '.'
}

func isLower(c byte) bool { return c >= 'a' && c <= 'z' }
func isDigit(c byte) bool { return c >= '0' && c <= '9' }
