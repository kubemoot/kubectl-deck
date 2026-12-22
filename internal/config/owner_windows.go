//go:build windows

package config

import "os"

// checkTrusted does nothing on Windows: permission bits and owners are not the model there.
func checkTrusted(string, os.FileInfo) error { return nil }
