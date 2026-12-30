package lock

import (
	"os"
	"strings"
	"testing"
)

func TestTheLoginLauncherHoldsTheAddressInAPrivateFile(t *testing.T) {
	const address = "http://x.localhost:1/.deck/session?t=abc"
	path, err := Store{Dir: t.TempDir() + "/run"}.WriteLoginLauncher(address)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), address) || !strings.Contains(path, "login-") {
		t.Fatalf("%v %s %s", err, path, data)
	}
	RemoveLauncher(path)
	if _, err := os.Stat(path); err == nil {
		t.Fatal("the page is left")
	}
}
