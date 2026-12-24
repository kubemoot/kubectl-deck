package kubeerr

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func TestTheCommonCausesGetPlainWords(t *testing.T) {
	gr := schema.GroupResource{Resource: "services"}
	cases := []struct {
		name string
		err  error
		kind Kind
		want string
	}{
		{"unauthorized", apierrors.NewUnauthorized("no"), Credentials, "the cluster refused your credentials (Unauthorized)"},
		{"unauthorized behind a wrap", fmt.Errorf("its API server did not answer: %w", apierrors.NewUnauthorized("x")), Credentials, "(Unauthorized)"},
		{"forbidden", apierrors.NewForbidden(gr, "s", errors.New("no")), Forbidden, "not allowed"},
		{"refused", errors.New(`Get "https://h:6443/version": dial tcp 10.0.0.1:6443: connect: connection refused`), Unreachable, "connection refused"},
		{"timeout", errors.New("dial tcp 10.0.0.1:6443: i/o timeout"), Unreachable, "timed out"},
		{"deadline", fmt.Errorf("slow: %w", context.DeadlineExceeded), Unreachable, "timed out"},
		{"no host", errors.New("dial tcp: lookup nope: no such host"), Unreachable, "no such host"},
		{"x509", errors.New("tls: failed to verify certificate: x509: certificate signed by unknown authority"), Certificate, "certificate signed by unknown authority"},
		{"plugin", errors.New(`getting credentials: exec: executable kubelogin not found`), Plugin, "the credential plugin kubelogin is not installed"},
		{"plugin lookup", errors.New(`exec: "aws": executable file not found in $PATH`), Plugin, "the credential plugin aws "},
		{"other", errors.New("something odd"), Other, "something odd"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			kind, words := Explain(c.err)
			if kind != c.kind || !strings.Contains(words, c.want) {
				t.Fatalf("%v %q", kind, words)
			}
		})
	}
	if k, w := Explain(nil); k != Other || w != "" {
		t.Fatal("no error, no words")
	}
}

func TestAdviceExistsForEveryNamedCauseAndNotForOther(t *testing.T) {
	for _, k := range []Kind{Credentials, Unreachable, Certificate, Plugin} {
		if Advice(k) == "" {
			t.Errorf("%v has no advice", k)
		}
	}
	if Advice(Other) != "" {
		t.Fatal("deck gives no advice for what it cannot name")
	}
}

func TestAForbiddenCallGetsRBACAdviceNotRenewCredentials(t *testing.T) {
	adv := Advice(Forbidden)
	if !strings.Contains(adv, "get and list rights") || strings.Contains(adv, "renew") {
		t.Fatalf("%q", adv)
	}
}

func TestIsForbiddenReadsAStatusAndTheTextOfOneInsideATunnelError(t *testing.T) {
	gr := schema.GroupResource{Resource: "pods"}
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"status", apierrors.NewForbidden(gr, "p", errors.New("no")), true},
		{"wrapped status", fmt.Errorf("x: %w", apierrors.NewForbidden(gr, "p", errors.New("no"))), true},
		{"flattened by the tunnel", errors.New(`error upgrading connection: pods "p" is forbidden: User "u" cannot create resource "pods/portforward"`), true},
		{"not found", apierrors.NewNotFound(gr, "p"), false},
		{"plain", errors.New("connection refused"), false},
		{"the word alone", errors.New("forbidden"), false},
	}
	for _, c := range cases {
		if got := IsForbidden(c.err); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestAClosedOrResetConnectionIsAnUnreachableCluster(t *testing.T) {
	closed := &url.Error{Op: "Get", URL: "https://127.0.0.1:1", Err: io.EOF}
	for reason, err := range map[string]error{
		"the connection was closed": closed,
		textConnReset:               errors.New("read: connection reset by peer"),
		"unreachable":               errors.New("connect: network is unreachable"),
	} {
		if kind, _ := Explain(err); kind != Unreachable || Cause(err) != reason {
			t.Errorf("%v: %v %q", err, kind, Cause(err))
		}
	}
	if kind, _ := Explain(io.EOF); kind == Unreachable {
		t.Error("an end of file that is no request's is not the cluster's")
	}
}

func TestOneAnswerDecidesWhetherTheClusterIsThere(t *testing.T) {
	gr := schema.GroupResource{Resource: "namespaces"}
	for name, c := range map[string]struct {
		err  error
		want Answer
	}{
		"nothing wrong": {nil, Heard},
		"401":           {apierrors.NewUnauthorized("x"), Heard},
		"403":           {apierrors.NewForbidden(gr, "kube-system", errors.New("x")), Heard},
		"404":           {apierrors.NewNotFound(gr, "kube-system"), Heard},
		"dial":          {&net.OpError{Op: "dial", Err: errors.New("x")}, NoAnswer},
		"name lookup":   {errors.New("dial tcp: lookup k: no such host"), NoAnswer},
		"end of file":   {&url.Error{Op: "Get", Err: io.EOF}, NoAnswer},
		"idle closed":   {&url.Error{Op: "Get", Err: errors.New("http: server closed idle connection")}, NoAnswer},
		"gone":          {errors.New("net/http: HTTP/1.x transport connection broken: x"), NoAnswer},
		"told":          {&NoAnswerError{Text: "down"}, NoAnswer},
		"silence":       {context.DeadlineExceeded, NoAnswer},
		"x509":          {errors.New("x509: certificate has expired"), Broken},
		"tls":           {errors.New("remote error: tls: bad certificate"), Broken},
		"plugin":        {errors.New("getting credentials: exec: executable kubelogin failed with exit code 1"), Broken},
		"canceled":      {context.Canceled, Broken},
	} {
		if got := Reachability(c.err); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
