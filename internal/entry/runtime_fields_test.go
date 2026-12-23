package entry

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestThePodAChosenForwardUsesNeverReachesTheSettingsFile(t *testing.T) {
	e := Entry{Name: "api", Kind: KindForward, Target: "app=api", Pod: "api-1-secretpod", Of: "deploy/secretdeploy"}
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "secretpod") || strings.Contains(string(b), "secretdeploy") {
		t.Fatalf("a run-only choice was written: %s", b)
	}
	var back Entry
	if err := json.Unmarshal([]byte(`{"name":"api","pod":"x","Pod":"x","of":"y","Of":"y"}`), &back); err != nil || back.Pod != "" || back.Of != "" {
		t.Fatalf("a settings file cannot set them either: %+v %v", back, err)
	}
}
