package entry

import (
	"encoding/json"
	"testing"
)

func TestPortRefReadsNumbersAndNames(t *testing.T) {
	cases := []struct {
		in     string
		want   PortRef
		number int
		isNum  bool
	}{
		{`8080`, "8080", 8080, true},
		{`"http"`, "http", 0, false},
		{`"8080"`, "8080", 8080, true},
	}
	for _, c := range cases {
		var p PortRef
		if err := json.Unmarshal([]byte(c.in), &p); err != nil || p != c.want {
			t.Errorf("%s: got %q, %v", c.in, p, err)
		}
		if n, ok := p.Number(); n != c.number || ok != c.isNum {
			t.Errorf("%s: Number() = %d, %v", c.in, n, ok)
		}
	}
}

func TestPortRefRejectsOtherTypes(t *testing.T) {
	for _, in := range []string{`true`, `[1]`, `{"a":1}`, `null1`} {
		var p PortRef
		if err := json.Unmarshal([]byte(in), &p); err == nil {
			t.Errorf("%s: want an error", in)
		}
	}
}

func TestPortRefWritesANumberWhenItIsOne(t *testing.T) {
	b, _ := json.Marshal(struct {
		A PortRef `json:"a"`
		B PortRef `json:"b"`
	}{"80", "http"})
	if string(b) != `{"a":80,"b":"http"}` {
		t.Fatalf("got %s", b)
	}
}

func TestPortRefNumberRefusesZeroAndNegative(t *testing.T) {
	for _, p := range []PortRef{"0", "-1", ""} {
		if _, ok := p.Number(); ok {
			t.Errorf("%q must not be a number", p)
		}
	}
}

func TestRuntimeFieldsAreNeverWritten(t *testing.T) {
	b, _ := json.Marshal(Entry{Name: "a", Kind: KindURL, Source: SourceService, Refused: "x", Disabled: "y", Cluster: "z", Key: "k"})
	if string(b) != `{"name":"a","kind":"url"}` {
		t.Fatalf("got %s", b)
	}
}

func TestLoginCommandIsTheKubectlCommandOfAHintAndNothingAfterIt(t *testing.T) {
	for hint, want := range map[string]string{
		"asks for a token: kubectl create token h -n ns --context c, or press c to set one":                                      "kubectl create token h -n ns --context c",
		"user and password, read with kubectl get secret -n ns s -o jsonpath='{.data.p}' | base64 -d (the user is in the key u)": "kubectl get secret -n ns s -o jsonpath='{.data.p}' | base64 -d",
		"creates the admin user on the first visit":                                                                              "",
		"": "",
	} {
		if got := LoginCommand(hint); got != want {
			t.Errorf("%q: got %q want %q", hint, got, want)
		}
	}
}
