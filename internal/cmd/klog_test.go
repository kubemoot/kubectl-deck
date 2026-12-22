package cmd

import (
	"os"
	"testing"

	"k8s.io/klog/v2"
)

// client-go logs through klog, which writes to standard error by default and would break into deck's own output.
func TestSilenceKlogWritesNothingToStandardError(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	// Windows cannot remove an open file, and TempDir removes its directory after this cleanup runs.
	t.Cleanup(func() { _ = f.Close() })
	saved := os.Stderr
	os.Stderr = f
	t.Cleanup(func() { os.Stderr = saved })
	silenceKlog()
	klog.ErrorS(os.ErrClosed, "Error copying from local connection to remote stream")
	klog.Warning("a warning")
	klog.Flush()
	info, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != 0 {
		b, _ := os.ReadFile(f.Name())
		t.Fatalf("klog wrote to standard error: %q", b)
	}
}
