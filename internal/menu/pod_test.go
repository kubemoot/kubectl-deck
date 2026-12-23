package menu

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestARowsPodIsNotPartOfTheCommandOutput(t *testing.T) {
	b, err := json.Marshal(Row{Name: "api", Pod: "api-1-secretpod"})
	if err != nil || strings.Contains(string(b), "secretpod") {
		t.Fatalf("%s %v", b, err)
	}
}
