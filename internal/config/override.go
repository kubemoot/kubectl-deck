package config

import (
	"fmt"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/weburl"
)

// overrideFieldProblems applies the rules entries and annotations follow to the fields an override sets: a target is
// svc/, pod/ or a selector, an address is an http or https one that the browser would open, a path starts with one
// slash, a token lifetime is a duration. The schema states the shapes; these are the rules it cannot.
func overrideFieldProblems(i int, o entry.Override) []string {
	var problems []string
	base := fmt.Sprintf("/overrides/%d", i)
	at := func(field, why string) {
		problems = append(problems, fmt.Sprintf("%s/%s: %s", base, field, why))
	}
	if o.Target != "" {
		problems = append(problems, targetProblem(base+"/target", o.Target)...)
	}
	if o.URL != "" {
		if _, err := weburl.Validate(o.URL); err != nil {
			at("url", err.Error())
		}
	}
	if o.Path != "" {
		if err := weburl.ValidPath(o.Path); err != nil {
			at("path", err.Error())
		}
	}
	return append(problems, credentialProblem(base, o.Credential)...)
}

// applyOverride puts the override's fields on a discovered entry. A field that breaks the rules above is left off and
// named in the entry's Refused text, as an annotation that breaks them is. A kind change drops the fields of the old
// kind, so a Service shown as a forward can become a link and the reverse.
func applyOverride(d entry.Entry, o entry.Override) entry.Entry {
	if o.Rename != "" {
		d.Name = o.Rename
	}
	d = applyLabels(d, o)
	d = applyKind(d, o)
	d = applyForwardFields(d, o)
	d = applyLinkFields(d, o)
	if o.Credential != nil {
		d.Credential = o.Credential
		d.Refused = ""
	}
	return completeness(d)
}

func applyLabels(d entry.Entry, o entry.Override) entry.Entry {
	if o.Group != "" {
		d.Group = o.Group
	}
	if o.Description != "" {
		d.Description = o.Description
	}
	if o.Context != "" {
		d.Context = o.Context
	}
	if o.User != "" {
		d.User = o.User
	}
	if o.Hotkey != "" {
		d.Hotkey = o.Hotkey
	}
	if o.Hide != nil {
		d.Hide = *o.Hide
	}
	if len(o.Tags) > 0 {
		d.Tags = o.Tags
	}
	return d
}

// applyKind switches the kind and clears what belongs to the others.
func applyKind(d entry.Entry, o entry.Override) entry.Entry {
	if o.Kind == "" || o.Kind == d.Kind {
		return d
	}
	d.Kind = o.Kind
	d.Disabled, d.Refused = "", ""
	switch o.Kind {
	case entry.KindForward:
		d.URL, d.Argv = "", nil
	case entry.KindURL:
		d.Target, d.RemotePort, d.LocalPort, d.Path, d.Argv = "", "", 0, "", nil
	case entry.KindCommand:
		d.URL, d.Target, d.RemotePort, d.LocalPort, d.Path = "", "", "", 0, ""
	}
	return d
}

// setGiven puts the override's value in place when the override gives one.
func setGiven(field *string, value string) {
	if value != "" {
		*field = value
	}
}

func applyForwardFields(d entry.Entry, o entry.Override) entry.Entry {
	if d.Kind != entry.KindForward {
		return d
	}
	if o.Namespace != "" {
		d.Namespace = o.Namespace
	}
	if o.Target != "" && validTarget(o.Target) {
		d.Target = o.Target
	}
	if o.RemotePort != "" {
		d.RemotePort = o.RemotePort
		d.Disabled = ""
	}
	if o.LocalPort != 0 {
		d.LocalPort = o.LocalPort
	}
	setGiven(&d.Host, o.Host)
	setGiven(&d.Via, o.Via)
	setGiven(&d.Start, o.Start)
	setGiven(&d.Login, o.Login)
	return withPath(d, o)
}

func applyLinkFields(d entry.Entry, o entry.Override) entry.Entry {
	switch d.Kind {
	case entry.KindURL:
		if u, err := weburl.Validate(o.URL); err == nil && o.URL != "" {
			d.URL = u
			d.Disabled, d.Refused = "", ""
		}
	case entry.KindCommand:
		if len(o.Argv) > 0 {
			d.Argv = o.Argv
			d.Disabled, d.Refused = "", ""
		}
	}
	return d
}

func withPath(d entry.Entry, o entry.Override) entry.Entry {
	if o.Path != "" && weburl.ValidPath(o.Path) == nil {
		d.Path = o.Path
	}
	return d
}

// completeness disables an entry that an override left without what its kind needs.
func completeness(d entry.Entry) entry.Entry {
	missing := ""
	switch d.Kind {
	case entry.KindForward:
		if d.Namespace == "" || d.Target == "" || d.RemotePort == "" {
			missing = "a forward needs a namespace, a target and a remote port"
		}
	case entry.KindURL:
		if d.URL == "" {
			missing = "a link needs an address: set url in the override"
		}
	case entry.KindCommand:
		if len(d.Argv) == 0 {
			missing = "a command entry needs a command"
		}
	}
	if missing != "" {
		d.Disabled = "the override is incomplete: " + missing
	}
	return d
}
