//go:build windows

package lock

import (
	"path/filepath"
	"testing"
)

func TestAStopRequestLiesNextToItsRecordInAWindowsFolder(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "run")}
	stem := requestKey().Name()
	if err := s.RequestStop(Record{Stem: stem, Info: Info{PID: 4, LocalPort: 5}}); err != nil {
		t.Fatal(err)
	}
	if got := s.requestPath(stem); got != s.Dir+`\`+stem+requestExt || len(s.Requests()) != 1 {
		t.Fatalf("%s %+v", got, s.Requests())
	}
}
