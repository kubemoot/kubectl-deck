// Package web holds the files the settings page serves, compiled into the binary: the page templates, one style sheet,
// one small script and the pinned htmx. Nothing is loaded from a network.
package web

import "embed"

// Files is the embedded static and template files. static/htmx.min.js is htmx 2.0.4, fetched from
// https://unpkg.com/htmx.org@2.0.4/dist/htmx.min.js, SHA-256
// e209dda5c8235479f3166defc7750e1dbcd5a5c1808b7792fc2e6733768fb447; a test in internal/settings checks the hash.
//
//go:embed static templates
var Files embed.FS
