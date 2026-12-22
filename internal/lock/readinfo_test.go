package lock

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeRecord(t *testing.T, s Store, name, body string) string {
	t.Helper()
	if err := s.prepare(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(s.Dir, name+infoExt)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReadInfoRefusesAFileThatIsTooLarge(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "run")}
	big := `{"pid":1,"localPort":3000,"entry":"` + strings.Repeat("a", maxRecordBytes) + `"}`
	p := writeRecord(t, s, key().Name(), big)
	if _, err := readInfo(p); err != errTooLarge {
		t.Errorf("got %v", err)
	}
	if got := s.List(context.Background()); len(got) != 0 {
		t.Errorf("an oversized record is ignored: %+v", got)
	}
}

func TestReadInfoRefusesALinkAndListIgnoresIt(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "run")}
	target := writeRecord(t, s, "target", `{"pid":1,"localPort":3000}`)
	link := filepath.Join(s.Dir, key().Name()+infoExt)
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if _, err := readInfo(link); err != errNotRegular {
		t.Errorf("got %v", err)
	}
	if got := s.List(context.Background()); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestReadInfoCleansAndCapsTheTextFields(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "run")}
	body := `{"pid":1,"localPort":3000,"entry":"` + strings.Repeat("e", 500) + `","context":"c\u001b[31mx","terminal":"` + strings.Repeat("é", 300) + `","namespace":"` + strings.Repeat("n", 129) + `"}`
	info, err := readInfo(writeRecord(t, s, key().Name(), body))
	if err != nil {
		t.Fatal(err)
	}
	if len([]rune(info.Entry)) != maxFieldRunes || len([]rune(info.Terminal)) != maxFieldRunes || len(info.Namespace) != maxFieldRunes {
		t.Errorf("caps: %d %d %d", len(info.Entry), len([]rune(info.Terminal)), len(info.Namespace))
	}
	if strings.ContainsRune(info.Context, 0x1b) {
		t.Errorf("an escape stayed: %q", info.Context)
	}
}

func TestListIgnoresARecordWhosePortIsOutOfRange(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "run")}
	for i, port := range []string{"-1", "65536", "99999999999"} {
		stem := strings.Repeat(string(rune('a'+i)), 32)
		writeRecord(t, s, stem, `{"pid":1,"localPort":`+port+`}`)
		if err := os.WriteFile(filepath.Join(s.Dir, stem+lockExt), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := s.List(context.Background()); len(got) != 0 {
		t.Errorf("%+v", got)
	}
}

func TestValidPortBounds(t *testing.T) {
	for p, want := range map[int]bool{0: true, 1: true, 65535: true, 65536: false, -5: false} {
		if validPort(p) != want {
			t.Errorf("%d", p)
		}
	}
}

func TestIsStemWantsLowercaseHexOfTheRightLength(t *testing.T) {
	for name, want := range map[string]bool{strings.Repeat("a", 32): true, strings.Repeat("A", 32): false, strings.Repeat("a", 30): false, strings.Repeat("g", 32): false, "": false} {
		if isStem(name) != want {
			t.Errorf("%q", name)
		}
	}
}

func TestARecordWithNoPortYetIsStartingWhenHeldAndStaleWhenNotAndIsNeverDialed(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "run")}
	held, err := s.Acquire(key(), Info{LocalPort: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	if got := s.List(context.Background()); len(got) != 1 || got[0].State != Starting || got[0].LocalPort != 0 {
		t.Fatalf("held: %+v", got)
	}
	other := key()
	other.Target = "svc/dead"
	writeRecord(t, s, other.Name(), `{"pid":1,"localPort":0}`)
	if err := os.WriteFile(filepath.Join(s.Dir, other.Name()+lockExt), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	states := map[string]RecordState{}
	for _, r := range s.List(context.Background()) {
		states[r.Stem] = r.State
	}
	if states[other.Name()] != Stale || states[key().Name()] != Starting {
		t.Errorf("%v", states)
	}
}
