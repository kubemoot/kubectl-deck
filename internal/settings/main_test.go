package settings

import (
	"os"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/testenv"
)

func TestMain(m *testing.M) { os.Exit(testenv.Run(m.Run)) }
