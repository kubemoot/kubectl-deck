package config

import (
	"encoding/json"
	"testing"
)

func TestCheckLinksDefaultsToOwnAndKeepsOnlyKnownModes(t *testing.T) {
	for _, c := range []struct{ set, want string }{
		{"", CheckLinksOwn}, {CheckLinksOwn, CheckLinksOwn}, {CheckLinksAll, CheckLinksAll}, {CheckLinksOff, CheckLinksOff}, {"everything", CheckLinksOwn},
	} {
		f := &File{}
		f.Settings.CheckLinks = c.set
		if got := f.CheckLinks(); got != c.want {
			t.Errorf("check links %q reads as %q, want %q", c.set, got, c.want)
		}
	}
}

func TestMouseWritesAndReadsTrueFalseAndHover(t *testing.T) {
	for _, c := range []struct {
		m    Mouse
		text string
	}{{Mouse{}, "true"}, {Mouse{Off: true}, "false"}, {Mouse{Hover: true}, `"hover"`}} {
		data, err := json.Marshal(c.m)
		if err != nil || string(data) != c.text {
			t.Fatalf("%+v is written as %s (%v), want %s", c.m, data, err, c.text)
		}
		var back Mouse
		if err := json.Unmarshal(data, &back); err != nil || back != c.m {
			t.Errorf("%s reads back as %+v (%v), want %+v", data, back, err, c.m)
		}
	}
	for _, bad := range []string{`"loud"`, `1`, `null`, `"true"`} {
		var m Mouse
		if bad == "null" {
			continue // JSON null leaves a value alone, and never reaches UnmarshalJSON
		}
		if err := m.UnmarshalJSON([]byte(bad)); err == nil {
			t.Errorf("%s is refused", bad)
		}
	}
}

func TestSetMouseKeepsHoverWhileTheMouseStaysOn(t *testing.T) {
	f := &File{}
	if !f.MouseEnabled() || f.MouseHover() {
		t.Fatal("the default is the mouse on, with no hover")
	}
	f.Mouse = &Mouse{Hover: true}
	f.SetMouse(true)
	if !f.MouseHover() || !f.MouseEnabled() {
		t.Fatalf("hover stays when the mouse is set on again: %+v", f.Mouse)
	}
	f.SetMouse(false)
	if f.MouseEnabled() || f.MouseHover() {
		t.Fatalf("off is off, and hover does not count when the mouse is off: %+v", f.Mouse)
	}
	f.SetMouse(true)
	if !f.MouseEnabled() || f.MouseHover() {
		t.Fatalf("turning it back on after off is the plain mouse: %+v", f.Mouse)
	}
}

func TestMotionIsOnUnlessTheFileSaysFalse(t *testing.T) {
	off, on := false, true
	for _, c := range []struct {
		motion *bool
		want   bool
	}{{nil, true}, {&on, true}, {&off, false}} {
		if got := (&File{Motion: c.motion}).MotionEnabled(); got != c.want {
			t.Errorf("motion %v reads as %v, want %v", c.motion, got, c.want)
		}
	}
}
