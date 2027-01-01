package config

import "testing"

func TestTheClipboardOptOutIsTheVariableWhenItIsSetElseTheSetting(t *testing.T) {
	no, yes := false, true
	for _, c := range []struct {
		env     string
		setting *bool
		off     bool
	}{
		{"", nil, false}, {"", &yes, false}, {"", &no, true},
		{"1", nil, true}, {"yes", &yes, true}, {"true", &yes, true}, {"anything", nil, true},
		{"0", &no, false}, {"false", &no, false}, {"0", nil, false},
	} {
		getenv := func(k string) string {
			if k == EnvNoClipboard {
				return c.env
			}
			return ""
		}
		f := &File{Settings: Settings{Clipboard: c.setting}}
		if got := f.ClipboardOff(getenv); got != c.off {
			t.Errorf("env %q, setting %v: off %v, want %v", c.env, c.setting, got, c.off)
		}
	}
}

func TestTheClipboardOptOutWithNoFileOrEnvironmentIsOn(t *testing.T) {
	var none *File
	if none.ClipboardOff(nil) || (&File{}).ClipboardOff(nil) {
		t.Error("with nothing set the login is copied")
	}
	if !none.ClipboardOff(func(string) string { return "1" }) {
		t.Error("the variable turns it off with no file")
	}
}
