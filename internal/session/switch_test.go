package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/auth"
	"github.com/kubemoot/kubectl-deck/internal/cluster"
	"github.com/kubemoot/kubectl-deck/internal/discovery"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
)

const otherIdentity = "https://home.example#uid2"

// connectTo is a Connect that gives the context a cluster of its own.
func (r *rig) connectTo(found ...entry.Entry) {
	other := &fakeForwarder{handle: &fakeHandle{updates: make(chan forward.Status, 4), done: make(chan struct{})}}
	other.handle.status = forward.Status{State: forward.Up, LocalPort: 4000}
	other.handle.updates <- other.handle.status
	r.s.Connect = func(_ context.Context, name string) (*Connection, error) {
		if name == "dead" {
			return nil, errors.New("cannot switch to dead: its API server did not answer")
		}
		return &Connection{
			Pin:       &cluster.Pinned{Context: name, Namespace: "apps", Identity: otherIdentity},
			Discover:  func(context.Context, discovery.Request) discovery.Result { return discovery.Result{Entries: found} },
			Forwarder: other,
			Auth:      func(entry.Entry) auth.Authenticator { return r.au },
		}, nil
	}
}

func TestSwitchPinsTheSessionToTheOtherContextAndLoadRunsDiscoveryThere(t *testing.T) {
	r := newRig(t)
	r.connectTo(entry.Entry{Name: "Argo", Kind: entry.KindURL, URL: "https://argo.example", Source: entry.SourceCatalog})
	pin, err := r.s.Switch(context.Background(), "homelab")
	if err != nil || pin.Context != "homelab" || r.s.Current().Context != "homelab" {
		t.Fatalf("%v %+v", err, pin)
	}
	m, err := r.s.Load(context.Background())
	if err != nil || len(m.Entries) != 1 || m.Entries[0].Name != "Argo" {
		t.Fatalf("discovery ran in the new context: %v %+v", err, m)
	}
	if again, err := r.s.Switch(context.Background(), "homelab"); err != nil || again != pin {
		t.Fatal("switching to the context deck is in changes nothing")
	}
}

func TestAContextThatCannotBeReachedLeavesTheSessionAsItWas(t *testing.T) {
	r := newRig(t)
	r.connectTo()
	before := r.s.Current()
	if _, err := r.s.Switch(context.Background(), "dead"); err == nil || r.s.Current() != before {
		t.Fatalf("%v: the session keeps its context", err)
	}
	r.s.Connect = nil
	if _, err := r.s.Switch(context.Background(), "x"); !errors.Is(err, ErrNoSwitch) {
		t.Fatalf("a session with no way to connect says so: %v", err)
	}
}

func TestForwardsOfTheOldContextKeepRunningAreCountedAndAreFoundAgainOnSwitchingBack(t *testing.T) {
	r := newRig(t)
	r.up(3000)
	r.connectTo()
	if _, err := r.s.Open(context.Background(), fwdEntry()); err != nil {
		t.Fatal(err)
	}
	if r.s.OtherForwards() != 0 {
		t.Fatal("none before a switch")
	}
	if _, err := r.s.Switch(context.Background(), "homelab"); err != nil {
		t.Fatal(err)
	}
	if r.s.OtherForwards() != 1 || r.fw.handle.stopped.Load() {
		t.Fatalf("the old forward runs on and is counted: %d stopped=%v", r.s.OtherForwards(), r.fw.handle.stopped.Load())
	}
	if st := r.s.Status(fwdEntry()); st.LocalPort != 0 {
		t.Fatalf("it is not shown as this context's: %+v", st)
	}
	r.switchBackAndReopen(t)
}

func (r *rig) switchBackAndReopen(t *testing.T) {
	t.Helper()
	r.s.Connect = func(context.Context, string) (*Connection, error) {
		return &Connection{Pin: &cluster.Pinned{Context: "prod", Identity: identity}, Discover: r.s.Discover, Forwarder: r.fw, Auth: r.s.Auth}, nil
	}
	if _, err := r.s.Switch(context.Background(), "prod"); err != nil {
		t.Fatal(err)
	}
	got, err := r.s.Open(context.Background(), fwdEntry())
	if err != nil || !got.Held || len(r.fw.starts) != 1 || r.s.OtherForwards() != 0 {
		t.Fatalf("switching back finds it still up: %+v %v starts=%d", got, err, len(r.fw.starts))
	}
	r.s.Close()
	if !r.fw.handle.stopped.Load() {
		t.Error("quit stops all of them")
	}
}

func TestSwitchingNeverWritesTheKubeconfigOrTheSettingsFile(t *testing.T) {
	r := newRig(t)
	r.connectTo()
	kube := filepath.Join(r.dir, "kubeconfig")
	if err := os.WriteFile(kube, []byte("current-context: prod\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.Switch(context.Background(), "homelab"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(kube); string(data) != "current-context: prod\n" {
		t.Fatalf("the kubeconfig changed: %s", data)
	}
	if _, err := os.Stat(r.s.Store.Path); err == nil {
		t.Fatal("a switch writes no settings file")
	}
}
