package settings

import (
	"errors"
	"regexp"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/entry"
)

// plainMessages say what to enter in each field, in words: the person never reads schema text, a pattern or a JSON path.
const (
	fieldCommand    = kindCommand
	fieldCredential = kindCredential
)

var plainMessages = map[string]string{
	"name":          "Enter a name, like Grafana",
	"kind":          "Choose what the entry opens",
	"url":           "Enter an address, like https://example.com",
	fieldNamespace:  "Enter the namespace of the Service, like monitoring",
	fieldTarget:     "Enter the Service name, like grafana",
	fieldRemotePort: "Enter a port from 1 to 65535",
	"localPort":     "Enter a port from 1 to 65535, or leave it empty",
	fieldCommand:    "Enter the command to run, one argument per line",
	"key":           "Use one letter or digit",
	"group":         "Check the group name",
	fieldTags:       "Use short words of lowercase letters, digits and hyphens, separated by commas",
	fieldCredential: "Choose where the credential is read from, and fill in what that source needs",
	"path":          "Enter a path that starts with /, like /dashboard/",
	fieldHost:       "Choose one of the addresses offered",
	fieldVia:        "Choose one of the ways offered",
	fieldStart:      "Choose one of the times offered",
	fieldLogin:      "Choose one of the ways offered",
}

const plainFallback = "A value in this form is not accepted. Check the fields and try again"

// wholeItems are the lists of the file: a refusal whose path ends at one of them is about an item as a whole, not a field.
var wholeItems = map[string]bool{"entries": true, "pages": true, "groups": true, "overrides": true}

var quotedName = regexp.MustCompile(`'([A-Za-z]+)'`)

// plainFields turns a validation error into messages beside fields, in words. A schema refusal is mapped field by
// field (the schema's own text is never shown), the plain sentences it carries are shown as they are, and the rules of
// deck itself, which are already written for a person, pass through. The other lines are not tied to a field.
func plainFields(err error) (map[string]string, []string) {
	var se *config.SchemaError
	if !errors.As(err, &se) {
		return fieldErrors(err)
	}
	fields := map[string]string{}
	for _, line := range se.Plain {
		field, msg := splitLine(line)
		setOnce(fields, field, msg)
	}
	unnamed := false
	for _, line := range se.Detail {
		unnamed = detailField(fields, line) || unnamed
	}
	// A refusal about something no field of the form names (the entry as a whole) is told once, in words, and only when
	// no field says what to fix.
	if unnamed && len(fields) == 0 {
		return fields, []string{plainFallback}
	}
	return fields, nil
}

// setOnce keeps the first message told for a field.
func setOnce(fields map[string]string, field, msg string) {
	if fields[field] == "" {
		fields[field] = msg
	}
}

// detailField maps one line of the schema's own detail to a message beside its field. It answers true for a refusal about
// an item as a whole, which no field names.
func detailField(fields map[string]string, line string) bool {
	field, msg := splitLine(line)
	switch {
	case strings.Contains(msg, "'not' failed"):
		// said in words by Plain
	case strings.Contains(msg, "missing propert"):
		for _, m := range quotedName.FindAllStringSubmatch(msg, -1) {
			setOnce(fields, m[1], plainFor(m[1]))
		}
	case wholeItems[field]:
		return true
	default:
		setOnce(fields, field, plainFor(field))
	}
	return false
}

func plainFor(field string) string {
	if m, ok := plainMessages[field]; ok {
		return m
	}
	return plainFallback
}

// splitLine splits "/entries/0/url: message" into the field (the last part of the path, or the one before an index)
// and the message.
func splitLine(line string) (field, msg string) {
	path, msg, _ := strings.Cut(strings.TrimSpace(line), ": ")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	field = parts[len(parts)-1]
	if len(parts) > 1 && strings.Trim(field, "0123456789") == "" {
		field = parts[len(parts)-2]
	}
	return field, msg
}

// kindFields are the fields each kind of entry uses besides the shared ones, and kindRequired the ones it must have.
var (
	kindFields = map[string][]string{
		entry.KindForward: {fieldNamespace, fieldTarget, fieldRemotePort, fieldLocalPort, "path", fieldHost, fieldVia, fieldStart, fieldLogin},
		entry.KindURL:     {"url"},
		entry.KindCommand: {fieldCommand},
	}
	kindRequired = map[string][]string{
		entry.KindForward: {fieldNamespace, fieldTarget, fieldRemotePort},
		entry.KindURL:     {"url"},
		entry.KindCommand: {fieldCommand},
	}
)

// pruneToKind leaves out of the entry the fields the schema forbids for its kind (a link has no Service target or
// command, a forward no address or command, a command no target or address), so a form switched from one kind to
// another saves only what the chosen kind uses. Fields the schema allows are left as they are.
func pruneToKind(e *entry.Entry) {
	switch e.Kind {
	case entry.KindForward:
		e.URL, e.Argv = "", nil
	case entry.KindURL:
		e.Target, e.Argv, e.Host, e.Via, e.Start, e.Login = "", nil, "", "", "", ""
	case entry.KindCommand:
		e.Target, e.URL, e.Host, e.Via, e.Start, e.Login = "", "", "", "", "", ""
	}
}
