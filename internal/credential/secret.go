// Package credential reads the credential an entry names and holds it in a type that cannot be
// printed by accident. A credential is read only when the person opens the entry, with the
// person's own kubeconfig or the programs they already use, and goes to the clipboard and nowhere
// else: not to a log, an error, a status line or a panic.
package credential

import (
	"encoding/json"
	"fmt"
	"log/slog"
)

// redacted stands for the credential wherever it would otherwise be printed.
const redacted = "[redacted]"

// Secret holds a credential. Every way of printing it, formatting it, logging it or encoding it
// writes "[redacted]". Reveal is the one way to read it, and the architecture rule
// credentials-never-logged-or-printed limits who may call it.
type Secret struct{ value string }

// NewSecret wraps a value.
func NewSecret(v string) Secret { return Secret{value: v} }

// Reveal returns the credential. Only the clipboard and authentication packages call it.
func (s Secret) Reveal() string { return s.value }

// Empty reports whether there is no credential.
func (s Secret) Empty() bool { return s.value == "" }

// String implements fmt.Stringer.
func (s Secret) String() string { return redacted }

// GoString implements fmt.GoStringer, so %#v is redacted too.
func (s Secret) GoString() string { return redacted }

// Format implements fmt.Formatter, so no verb prints the value.
func (s Secret) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(redacted)) }

// MarshalJSON implements json.Marshaler.
func (s Secret) MarshalJSON() ([]byte, error) { return json.Marshal(redacted) }

// MarshalText implements encoding.TextMarshaler.
func (s Secret) MarshalText() ([]byte, error) { return []byte(redacted), nil }

// LogValue implements slog.LogValuer.
func (s Secret) LogValue() slog.Value { return slog.StringValue(redacted) }
