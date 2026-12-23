package cmd

import (
	"os"
	"testing"
)

func TestDevNullAndAPipeAreNotTerminals(t *testing.T) {
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = null.Close() })
	if isTerminal(null) {
		t.Error("/dev/null is a character device but not a terminal")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	t.Cleanup(func() { _ = w.Close() })
	if isTerminal(r) || isTerminal(w) {
		t.Error("a pipe is not a terminal")
	}
}

func TestTheMenuDoesNotStartOnADeadStandardInput(t *testing.T) {
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = null.Close() })
	saved := os.Stdin
	os.Stdin = null
	defer func() { os.Stdin = saved }()
	if newApp().terminal() {
		t.Fatal("the menu needs a terminal on standard input and output; /dev/null is neither")
	}
}
