package credential

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	authv1 "k8s.io/api/authentication/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/execx"
)

// fakeValue builds a value at run time, so no credential-shaped literal sits in the source.
func fakeValue(parts ...string) string { return strings.Join(parts, "-") }

func TestParseAnnotationAcceptsTheThreeForms(t *testing.T) {
	cases := []struct {
		in   string
		want entry.Credential
	}{
		{"secret:grafana-admin/admin-password", entry.Credential{Source: "secret", Namespace: "mon", Name: "grafana-admin", Key: "admin-password"}},
		{"secret:a.b/KEY_1.x", entry.Credential{Source: "secret", Namespace: "mon", Name: "a.b", Key: "KEY_1.x"}},
		{"token:dash-sa", entry.Credential{Source: "token", Namespace: "mon", ServiceAccount: "dash-sa", TTL: "1h"}},
		{"none", entry.Credential{Source: "none"}},
	}
	for _, c := range cases {
		got, err := ParseAnnotation("mon", c.in)
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		if fmt.Sprint(*got) != fmt.Sprint(c.want) {
			t.Errorf("%q: got %+v want %+v", c.in, *got, c.want)
		}
	}
}

func TestParseAnnotationRefusesAnythingElse(t *testing.T) {
	cases := map[string]string{
		"other namespace secret":   "secret:kube-system/admin/password",
		"other namespace sa":       "token:kube-system/admin",
		"sa with colon namespace":  "token:other:sa",
		"no slash":                 "secret:grafana-admin",
		"empty":                    "",
		"only prefix":              "secret:",
		"empty name":               "secret:/key",
		"empty key":                "secret:name/",
		"uppercase scheme":         "SECRET:name/key",
		"uppercase name":           "secret:Name/key",
		"uppercase token scheme":   "Token:sa",
		"uppercase none":           "None",
		"command":                  "command:cat /etc/passwd",
		"env":                      "env:HOME",
		"kubeconfig":               "kubeconfig",
		"kubeconfig token":         "kubeconfig:token",
		"pass literal":             "pass:hunter2",
		"leading space":            " secret:a/b",
		"trailing space":           "secret:a/b ",
		"key with slash path":      "secret:a/b/c",
		"key dot dot":              "secret:a/..",
		"key with space":           "secret:a/b c",
		"name with underscore":     "secret:a_b/key",
		"name starts with dash":    "secret:-a/key",
		"name ends with dot":       "secret:a./key",
		"newline injection":        "secret:a/b\nsecret:c/d",
		"escape in key":            "secret:a/b\x1b[2J",
		"empty token name":         "token:",
		"too long name":            "token:" + strings.Repeat("a", 254),
		"none with suffix":         "none:x",
		"shell metacharacters":     "secret:a/b;rm",
		"dollar expansion":         "secret:$(id)/key",
		"unicode lookalike scheme": "sеcret:a/b",
	}
	for name, in := range cases {
		cred, err := ParseAnnotation("mon", in)
		if err == nil || cred != nil {
			t.Errorf("%s (%q): want a refusal, got %+v", name, in, cred)
			continue
		}
		if !errors.Is(err, ErrRefused) {
			t.Errorf("%s: error does not wrap ErrRefused: %v", name, err)
		}
	}
}

func TestSecretIsRedactedEverywhere(t *testing.T) {
	v := fakeValue("value", "never", "shown")
	s := NewSecret(v)
	var logBuf strings.Builder
	slog.New(slog.NewTextHandler(&logBuf, nil)).Info("opened", "credential", s)
	j, _ := json.Marshal(map[string]any{"c": s})
	outs := []string{
		fmt.Sprint(s), fmt.Sprintf("%v %+v %#v %s %q %x %d", s, s, s, s, s, s, s),
		string(j), logBuf.String(), fmt.Sprint(&s), fmt.Sprint([]Secret{s}),
		fmt.Sprint(struct{ C Secret }{s}), fmt.Sprintf("%+v", struct{ C Secret }{s}),
		fmt.Errorf("failed with %v", s).Error(),
	}
	for _, o := range outs {
		if strings.Contains(o, v) || !strings.Contains(o, "redacted") {
			t.Errorf("not redacted: %q", o)
		}
	}
	if s.Reveal() != v || s.Empty() || !(Secret{}).Empty() {
		t.Fatal("Reveal and Empty")
	}
}

func newClient(objs ...runtime.Object) *fake.Clientset {
	cs := fake.NewSimpleClientset(objs...)
	cs.PrependReactor("create", "serviceaccounts", func(a clienttesting.Action) (bool, runtime.Object, error) {
		ca, ok := a.(clienttesting.CreateAction)
		if !ok || ca.GetSubresource() != "token" {
			return false, nil, nil
		}
		req := ca.GetObject().(*authv1.TokenRequest)
		return true, &authv1.TokenRequest{Status: authv1.TokenRequestStatus{Token: fakeValue("tok", fmt.Sprint(*req.Spec.ExpirationSeconds))}}, nil
	})
	return cs
}

func secretObj(ns, name, key, val string) *corev1.Secret {
	return &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name}, Data: map[string][]byte{key: []byte(val)}}
}

func TestResolveSecret(t *testing.T) {
	val := fakeValue("pw", "one")
	r := Resolver{Client: newClient(secretObj("mon", "g", "password", val), secretObj("mon", "empty", "password", ""))}
	got, err := r.Resolve(context.Background(), entry.Credential{Source: "secret", Name: "g", Key: "password"}, "mon")
	if err != nil || got.Reveal() != val {
		t.Fatalf("got %v, %v", got, err)
	}
	for name, c := range map[string]entry.Credential{
		"no such secret":  {Source: "secret", Name: "nope", Key: "password"},
		"no such key":     {Source: "secret", Name: "g", Key: "other"},
		"empty value":     {Source: "secret", Name: "empty", Key: "password"},
		"other namespace": {Source: "secret", Namespace: "elsewhere", Name: "g", Key: "password"},
	} {
		if _, err := r.Resolve(context.Background(), c, "mon"); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestResolveSecretErrorNamesNoValue(t *testing.T) {
	val := fakeValue("pw", "two")
	r := Resolver{Client: newClient(secretObj("mon", "g", "password", val))}
	_, err := r.Resolve(context.Background(), entry.Credential{Source: "secret", Name: "g", Key: "missing"}, "mon")
	if err == nil || strings.Contains(err.Error(), val) {
		t.Fatalf("got %v", err)
	}
}

func TestResolveToken(t *testing.T) {
	r := Resolver{Client: newClient()}
	got, err := r.Resolve(context.Background(), entry.Credential{Source: "token", ServiceAccount: "dash"}, "mon")
	if err != nil || got.Reveal() != "tok-3600" {
		t.Fatalf("default ttl is 1h: %v %v", got, err)
	}
	got, err = r.Resolve(context.Background(), entry.Credential{Source: "token", ServiceAccount: "dash", TTL: "30m"}, "mon")
	if err != nil || got.Reveal() != "tok-1800" {
		t.Fatalf("ttl 30m: %v %v", got, err)
	}
	if got, err := r.Resolve(context.Background(), entry.Credential{Source: "token", ServiceAccount: "dash", TTL: "24h"}, "mon"); err != nil || got.Reveal() != "tok-86400" {
		t.Fatalf("24h is the longest allowed: %v %v", got, err)
	}
	for _, ttl := range []string{"1m", "bogus", "-1h", "24h1s", "48h", "8760h"} {
		if _, err := r.Resolve(context.Background(), entry.Credential{Source: "token", ServiceAccount: "dash", TTL: ttl}, "mon"); err == nil {
			t.Errorf("ttl %q: want an error", ttl)
		}
	}
}

func TestResolveTokenAPIErrorAndEmptyToken(t *testing.T) {
	cs := fake.NewSimpleClientset()
	cs.PrependReactor("create", "serviceaccounts", func(clienttesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("forbidden")
	})
	if _, err := (Resolver{Client: cs}).Resolve(context.Background(), entry.Credential{Source: "token", ServiceAccount: "x"}, "n"); err == nil {
		t.Fatal("want an error")
	}
	cs2 := fake.NewSimpleClientset()
	cs2.PrependReactor("create", "serviceaccounts", func(clienttesting.Action) (bool, runtime.Object, error) {
		return true, &authv1.TokenRequest{}, nil
	})
	if _, err := (Resolver{Client: cs2}).Resolve(context.Background(), entry.Credential{Source: "token", ServiceAccount: "x"}, "n"); err == nil {
		t.Fatal("want an error for an empty token")
	}
}

func TestResolveCommandRunsWithNoShell(t *testing.T) {
	val := fakeValue("from", "cmd")
	var seen []string
	r := Resolver{Runner: execx.RunnerFunc(func(_ context.Context, argv []string, _ string) ([]byte, error) {
		seen = argv
		return []byte(val + "\r\n"), nil
	})}
	got, err := r.Resolve(context.Background(), entry.Credential{Source: "command", Command: []string{"pass", "show", "x; rm -rf /"}}, "")
	if err != nil || got.Reveal() != val {
		t.Fatalf("got %v, %v", got, err)
	}
	if len(seen) != 3 || seen[2] != "x; rm -rf /" {
		t.Fatalf("the arguments changed: %q", seen)
	}
}

func TestResolveCommandFailures(t *testing.T) {
	failing := Resolver{Runner: execx.RunnerFunc(func(context.Context, []string, string) ([]byte, error) { return nil, errors.New("exit 1") })}
	if _, err := failing.Resolve(context.Background(), entry.Credential{Source: "command", Command: []string{"x"}}, ""); err == nil {
		t.Fatal("want an error")
	}
	empty := Resolver{Runner: execx.RunnerFunc(func(context.Context, []string, string) ([]byte, error) { return []byte("\n"), nil })}
	if _, err := empty.Resolve(context.Background(), entry.Credential{Source: "command", Command: []string{"x"}}, ""); err == nil {
		t.Fatal("an empty output must be an error")
	}
	if _, err := (Resolver{}).Resolve(context.Background(), entry.Credential{Source: "command", Command: []string{"x"}}, ""); err == nil {
		t.Fatal("no runner must be an error")
	}
}

func TestResolveEnv(t *testing.T) {
	val := fakeValue("env", "val")
	r := Resolver{Getenv: func(k string) string {
		if k == "DECK_TEST_PW" {
			return val
		}
		return ""
	}}
	got, err := r.Resolve(context.Background(), entry.Credential{Source: "env", Variable: "DECK_TEST_PW"}, "")
	if err != nil || got.Reveal() != val {
		t.Fatalf("got %v, %v", got, err)
	}
	_, err = r.Resolve(context.Background(), entry.Credential{Source: "env", Variable: "UNSET_ONE"}, "")
	if err == nil || !strings.Contains(err.Error(), "UNSET_ONE") {
		t.Fatalf("want an error naming the variable: %v", err)
	}
}

func TestResolveNoneAndUnknown(t *testing.T) {
	r := Resolver{}
	if _, err := r.Resolve(context.Background(), entry.Credential{Source: "none"}, ""); !errors.Is(err, ErrNone) {
		t.Fatalf("none: %v", err)
	}
	if _, err := r.Resolve(context.Background(), entry.Credential{Source: "literal"}, ""); err == nil {
		t.Fatal("an unknown source must fail")
	}
	if _, err := r.Resolve(context.Background(), entry.Credential{Source: "secret", Name: "a", Key: "b"}, "n"); err == nil {
		t.Fatal("no client must fail")
	}
}
