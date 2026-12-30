// Package web holds the files the settings page serves, compiled into the binary: the page templates, one style sheet,
// one small script and the pinned htmx. Nothing is loaded from a network.
package web

import "embed"

// Files is the embedded static and template files. static/htmx.min.js is htmx, the file
// dist/htmx.min.js of the npm package htmx.org; its version is recorded in internal/settings/vendored_test.go, and
// tests there check the version and the SHA-256.
//
//go:embed static templates
var Files embed.FS
