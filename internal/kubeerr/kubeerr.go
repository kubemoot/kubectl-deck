// Package kubeerr says in plain words why a call to a cluster failed: the credentials were refused, the account may not
// do it, the cluster could not be reached, a certificate is wrong, or a credential plugin is missing. Anything else keeps its own text.
package kubeerr

import (
	"context"
	"errors"
	"io"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

// Kind is the cause of a failure, as far as deck can tell.
type Kind int

// The words of the two network failures deck names more than once.
const (
	textConnRefused = "connection refused"
	textNoSuchHost  = "no such host"
	textConnReset   = "connection reset"
	textBrokenPipe  = "broken pipe"
	// What the HTTP client says when the other side closed a connection it was about to use or was using.
	textIdleClosed = "server closed idle connection"
	textConnGone   = "transport connection broken"
	textUseClosed  = "use of closed network connection"
)

// The causes deck names. Other is anything deck cannot name: its text is shown as it is.
const (
	Other Kind = iota
	Credentials
	Forbidden
	Unreachable
	Certificate
	Plugin
)

var pluginName = regexp.MustCompile(`executable "?([^"\s:]+)"? (?:file )?not found|exec: "([^"]+)": executable file not found`)

// Answer is what a call to the server says about reaching it.
type Answer int

// The answers. Every decision about whether the cluster is there goes by them.
const (
	// Heard means the server answered, a refusal of the credentials or of the account included.
	Heard Answer = iota
	// NoAnswer means nothing came back: the dial, the name lookup or the connection failed, or there was silence.
	NoAnswer
	// Broken means the call failed for a reason of its own (a certificate, a credential plugin, a cancellation), which is
	// reported as itself.
	Broken
)

// Reachability says what the error of a call to the server means for reaching it.
func Reachability(err error) Answer {
	var status apierrors.APIStatus
	if err == nil || errors.As(err, &status) {
		return Heard
	}
	switch kind, _ := Explain(err); kind {
	case Credentials, Forbidden:
		return Heard
	case Unreachable:
		return NoAnswer
	}
	return Broken
}

// NoAnswerError is a request that got no answer, told in the words given. It wraps nothing, so client-go does not ask
// again.
type NoAnswerError struct{ Text string }

func (e *NoAnswerError) Error() string { return e.Text }

// Explain classifies the error and returns the cause in words that start with a lower-case letter and carry no full
// stop, so they read after a colon. For Other the words are the error's own text.
func Explain(err error) (Kind, string) {
	if err == nil {
		return Other, ""
	}
	text := err.Error()
	switch {
	case apierrors.IsUnauthorized(err) || strings.Contains(text, "Unauthorized"):
		return Credentials, "the cluster refused your credentials (Unauthorized)"
	case apierrors.IsForbidden(err):
		return Forbidden, "your account is not allowed to do this (Forbidden)"
	case strings.Contains(text, "x509:") || strings.Contains(text, "tls: "):
		return Certificate, "a certificate problem (" + detail(text, "x509:", "tls:") + ")"
	}
	if words, ok := plugin(text); ok {
		return Plugin, words
	}
	if unreachable(err, text) {
		return Unreachable, "the cluster did not answer (" + Cause(err) + ")"
	}
	return Other, text
}

// plugin is the words for a credential plugin that is missing or failed, when the error is one.
func plugin(text string) (string, bool) {
	if m := pluginName.FindStringSubmatch(text); m != nil {
		return "the credential plugin " + firstNonEmpty(m[1], m[2]) + " is not installed or not on your PATH", true
	}
	if strings.Contains(text, "getting credentials: exec:") {
		return "the credential plugin failed (" + detail(text, "exec:") + ")", true
	}
	return "", false
}

// forbiddenText is how the API server words a refusal of the account, which a tunnel's error keeps as plain text when
// it could not keep the error itself.
const forbiddenText = " is forbidden: "

// IsForbidden says whether the cluster refused the account the right to do this: a Forbidden status, or the text of one
// inside the error of a port-forward, which flattens the status it got.
func IsForbidden(err error) bool {
	return err != nil && (apierrors.IsForbidden(err) || strings.Contains(err.Error(), forbiddenText))
}

// Advice is the sentence that tells the person what to do about the cause, or empty when deck cannot say.
func Advice(k Kind) string {
	switch k {
	case Credentials:
		return "kubectl fails the same way; renew that context's credentials."
	case Forbidden:
		return "Your credentials work, but your account lacks the rights: ask for get and list rights on it (RBAC)."
	case Unreachable:
		return "Check that the cluster is running and that you can reach it."
	case Certificate:
		return "Check the certificate and the certificate authority of that context in your kubeconfig."
	case Plugin:
		return "Install the plugin, or fix the exec command of that context in your kubeconfig."
	}
	return ""
}

func unreachable(err error, text string) bool {
	if errors.Is(err, context.DeadlineExceeded) || dropped(err) || unsent(err) || socketLost(err) {
		return true
	}
	for _, s := range []string{textConnRefused, "i/o timeout", "context deadline exceeded", textNoSuchHost, "Client.Timeout", "network is unreachable", "no route to host", textConnReset, textBrokenPipe, textIdleClosed, textConnGone, textUseClosed} {
		if strings.Contains(text, s) {
			return true
		}
	}
	return false
}

// unsent says the request never got as far as an answer: it was already told so, or the dial or a network wait failed.
func unsent(err error) bool {
	var told *NoAnswerError
	var op *net.OpError
	var wait net.Error
	return errors.As(err, &told) || (errors.As(err, &op) && op.Op == "dial") || (errors.As(err, &wait) && wait.Timeout())
}

// socketLost says the socket failed because the other side refused, reset or gave up the connection.
func socketLost(err error) bool {
	return isAny(err, refusedErrnos) || isAny(err, resetErrnos) || isAny(err, closedErrnos)
}

// Cause is the short reason a server could not be reached.
func Cause(err error) string {
	text := err.Error()
	switch {
	case refused(err, text):
		return textConnRefused
	case strings.Contains(text, textNoSuchHost):
		return textNoSuchHost
	case timedOut(err, text):
		return "timed out"
	case isAny(err, resetErrnos) || strings.Contains(text, textConnReset):
		return textConnReset
	case closed(err, text):
		return "the connection was closed"
	}
	return "unreachable"
}

func refused(err error, text string) bool {
	return isAny(err, refusedErrnos) || strings.Contains(text, textConnRefused)
}

func timedOut(err error, text string) bool {
	return errors.Is(err, context.DeadlineExceeded) || containsAny(text, "timeout", "deadline")
}

func closed(err error, text string) bool {
	return dropped(err) || isAny(err, closedErrnos) || containsAny(text, textBrokenPipe, textIdleClosed, textConnGone, textUseClosed)
}

func containsAny(text string, parts ...string) bool {
	return slices.ContainsFunc(parts, func(p string) bool { return strings.Contains(text, p) })
}

// dropped says a request ended because the other side closed the connection before it answered.
func dropped(err error) bool {
	var u *url.Error
	return errors.As(err, &u) && (errors.Is(u, io.EOF) || errors.Is(u, io.ErrUnexpectedEOF))
}

// detail is the text after the first marker found, which is the part of a TLS error a person can use.
func detail(text string, markers ...string) string {
	for _, m := range markers {
		if i := strings.Index(text, m); i >= 0 {
			return strings.TrimSpace(text[i+len(m):])
		}
	}
	return text
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
