package entry

import (
	"encoding/json"
	"testing"
)

func TestValidViaKnowsTheTwoWaysAndNothingElse(t *testing.T) {
	for _, v := range []string{"", ViaForward, ViaProxy} {
		if !ValidVia(v) {
			t.Errorf("%q is a via", v)
		}
	}
	for _, v := range []string{"Proxy", "tunnel", "forward ", "services/proxy"} {
		if ValidVia(v) {
			t.Errorf("%q is not a via", v)
		}
	}
}

func TestViasListsTheChoicesTheSettingsPageOffers(t *testing.T) {
	if len(Vias) != 3 || Vias[0] != "" || Vias[1] != ViaForward || Vias[2] != ViaProxy {
		t.Errorf("%q", Vias)
	}
}

func TestLocalSchemeIsPlainHTTPThroughTheProxyWhateverThePort(t *testing.T) {
	cases := []struct {
		via  string
		port PortRef
		want string
	}{
		{"", "80", "http"},
		{"", "443", "https"},
		{ViaForward, "https", "https"},
		{ViaProxy, "443", "http"},
		{ViaProxy, "https", "http"},
		{ViaProxy, "8080", "http"},
	}
	for _, c := range cases {
		if got := (Entry{Via: c.via, RemotePort: c.port}).LocalScheme(); got != c.want {
			t.Errorf("via %q port %q: %s, want %s", c.via, c.port, got, c.want)
		}
		if got := SchemeVia(c.via, c.port); got != c.want {
			t.Errorf("SchemeVia(%q, %q) = %s, want %s", c.via, c.port, got, c.want)
		}
	}
}

func TestViaIsReadAndWrittenAsAJSONField(t *testing.T) {
	var e Entry
	if err := json.Unmarshal([]byte(`{"name":"g","via":"proxy"}`), &e); err != nil || e.Via != ViaProxy {
		t.Fatalf("%+v %v", e, err)
	}
	out, _ := json.Marshal(Entry{Name: "g"})
	if string(out) != `{"name":"g"}` {
		t.Errorf("an entry with no via writes none: %s", out)
	}
	var o Override
	if err := json.Unmarshal([]byte(`{"name":"g","via":"forward"}`), &o); err != nil || o.Via != ViaForward {
		t.Fatalf("%+v %v", o, err)
	}
}
