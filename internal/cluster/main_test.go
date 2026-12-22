package cluster

import (
	"os"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/testenv"
)

// TestMain keeps pinning tests off the person's home and off the in-cluster settings of a CI runner.
func TestMain(m *testing.M) { os.Exit(testenv.Run(m.Run)) }
