package session

import (
	"os"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/testenv"
)

// TestMain keeps this package's tests away from the person's real home.
func TestMain(m *testing.M) { os.Exit(testenv.Run(m.Run)) }
