package discovery

import (
	"errors"
	"testing"
)

func TestAnyFailedCallMakesADiscoveryIncomplete(t *testing.T) {
	var r Result
	if r.Incomplete {
		t.Fatal("nothing failed")
	}
	r.noteFailure("list services", errors.New("boom"))
	if !r.Incomplete {
		t.Fatal("a failed call left the discovery complete")
	}
}
