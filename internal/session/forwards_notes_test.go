package session

import (
	"reflect"
	"testing"
)

func TestNotesSayWhatTheLiveListLeavesOut(t *testing.T) {
	cases := map[string]struct {
		in   Forwards
		want []string
	}{
		"nothing":  {Forwards{}, nil},
		"one each": {Forwards{Stale: 1, Starting: 1}, []string{"1 stale record ignored: the deck that held it ended", "1 forward is held but not answering, so not listed as up"}},
		"several":  {Forwards{Stale: 2, Starting: 3}, []string{"2 stale records ignored: the deck that held them ended", "3 forwards are held but not answering, so not listed as up"}},
	}
	for name, c := range cases {
		if got := c.in.Notes(); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %q", name, got)
		}
	}
}
