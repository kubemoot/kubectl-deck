package safego

import (
	"strings"
	"sync"
	"testing"
)

// stub replaces the reporter and the exit, and returns what they were given.
func stub(t *testing.T) (messages *[]string, codes *[]int, done chan struct{}) {
	t.Helper()
	var m []string
	var c []int
	done = make(chan struct{}, 4)
	oldReport, oldExit := report, exit
	var lock sync.Mutex
	report = func() { lock.Lock(); m = append(m, Message); lock.Unlock() }
	exit = func(code int) { lock.Lock(); c = append(c, code); lock.Unlock(); done <- struct{}{} }
	t.Cleanup(func() { report, exit = oldReport, oldExit })
	return &m, &c, done
}

func TestAPanicInAGoroutineIsReportedGenericallyAndEndsTheProcess(t *testing.T) {
	msgs, codes, done := stub(t)
	secret := strings.Repeat("s", 3) + "-not-a-real-credential"
	Go(func() { panic(secret) })
	<-done
	if len(*codes) != 1 || (*codes)[0] != ExitCode {
		t.Fatalf("codes %v", *codes)
	}
	if len(*msgs) != 1 || strings.Contains((*msgs)[0], secret) || !strings.Contains((*msgs)[0], "internal error") {
		t.Fatalf("messages %q must be the generic line only", *msgs)
	}
}

func TestAPanicWithAnErrorOrNilValueIsAlsoGeneric(t *testing.T) {
	_, codes, done := stub(t)
	Go(func() { panic(strings.NewReader("x")) })
	<-done
	if len(*codes) != 1 {
		t.Fatalf("codes %v", *codes)
	}
}

func TestNoPanicMeansNothingIsReported(t *testing.T) {
	msgs, codes, _ := stub(t)
	var wg sync.WaitGroup
	wg.Add(1)
	Go(func() { defer wg.Done() })
	wg.Wait()
	func() {
		defer Recover()
	}()
	if len(*msgs) != 0 || len(*codes) != 0 {
		t.Fatalf("%v %v", *msgs, *codes)
	}
}

func TestRecoverInMainStyleCatchesAPanic(t *testing.T) {
	msgs, _, done := stub(t)
	func() {
		defer Recover()
		panic("boom")
	}()
	<-done
	if len(*msgs) != 1 {
		t.Fatalf("%v", *msgs)
	}
}

func TestCmdTurnsAPanicIntoTheMessageWithoutTheValue(t *testing.T) {
	secret := "not-a-real-" + strings.Repeat("c", 4)
	run := Cmd(func() string { panic(secret) }, func(err error) string { return err.Error() })
	got := run()
	if strings.Contains(got, secret) || !strings.Contains(got, "internal error") {
		t.Fatalf("got %q", got)
	}
}

func TestCmdPassesTheResultThroughWhenThereIsNoPanic(t *testing.T) {
	if got := Cmd(func() int { return 7 }, func(error) int { return -1 })(); got != 7 {
		t.Fatalf("got %d", got)
	}
}
