package execx

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestAttachedRunsWithTheStreamsAndReportsTheExitStatus(t *testing.T) {
	var out bytes.Buffer
	status, err := Attached(helper(t, "stdin"), nil, strings.NewReader("typed"), &out, &out, Relay{})
	if err != nil || status != 0 || out.String() != "typed" {
		t.Fatalf("%d %v %q", status, err, out.String())
	}
	status, err = Attached(helper(t, "fail"), nil, nil, &out, &out, Relay{})
	if err != nil || status != 3 {
		t.Fatalf("%d %v", status, err)
	}
}

func TestAttachedSaysWhenTheProgramDidNotRun(t *testing.T) {
	if _, err := Attached([]string{"no-such-program-for-deck"}, nil, nil, os.Stdout, os.Stderr, Relay{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("%v", err)
	}
	if _, err := Attached(nil, nil, nil, nil, nil, Relay{}); !errors.Is(err, ErrNoProgram) {
		t.Fatalf("%v", err)
	}
}
