//go:build !windows

package execx

import "testing"

func TestAProgramEndedByASignalExitsWithItsNumberAbove128(t *testing.T) {
	const killed = 128 + 9
	status, err := Attached(helper(t, "killed"), nil, nil, nil, nil)
	if err != nil || status != killed {
		t.Fatalf("%d %v, want %d", status, err, killed)
	}
}
