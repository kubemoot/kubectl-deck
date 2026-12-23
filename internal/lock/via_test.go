package lock

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/loopback"
)

func TestTheRecordSaysWhetherTheForwardIsAProxyAndAnotherDeckReadsIt(t *testing.T) {
	l, err := loopback.Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	dir := t.TempDir()
	h, err := Store{Dir: dir}.Acquire(key(), Info{LocalPort: portOf(l.Addr().String()), RemotePort: "http", Via: "proxy"})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Release()
	state, info := Store{Dir: dir}.Inspect(context.Background(), key())
	if state != Live || info.Via != "proxy" {
		t.Fatalf("%v %+v", state, info)
	}
	if records := (Store{Dir: dir}).List(context.Background()); len(records) != 1 || records[0].Via != "proxy" {
		t.Fatalf("%+v", records)
	}
}

func TestARecordWithNoViaIsAPortForward(t *testing.T) {
	dir := t.TempDir()
	h, err := Store{Dir: dir}.Acquire(key(), Info{LocalPort: 1, RemotePort: "http"})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Release()
	data, err := os.ReadFile(filepath.Join(dir, key().Name()+infoExt))
	if err != nil || strings.Contains(string(data), "via") {
		t.Fatalf("%s %v", data, err)
	}
}

func TestAViaReadFromARecordIsCleanedLikeEveryOtherTextField(t *testing.T) {
	got := cleaned(Info{Via: "pro\x1b[2Jxy"})
	if strings.ContainsRune(got.Via, '\x1b') {
		t.Fatalf("%q", got.Via)
	}
}
