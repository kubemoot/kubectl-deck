package settings

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// openStream opens the page's event stream the way the browser does and returns a function that closes it.
func openStream(t *testing.T, r *rig, c *http.Cookie) (closeStream func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, "GET", r.base+"/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(c)
	resp, err := r.cli.Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" {
		cancel()
		t.Fatalf("%d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if line, err := bufio.NewReader(resp.Body).ReadString('\n'); err != nil || line != ": connected\n" {
		cancel()
		t.Fatalf("the stream starts with a comment: %q %v", line, err)
	}
	t.Cleanup(cancel)
	return func() { cancel(); _ = resp.Body.Close() }
}

func (r *rig) connections() int {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	return r.s.conns
}

// waitConnections waits, by state, until n pages are connected.
func waitConnections(t *testing.T, r *rig, n int) {
	t.Helper()
	for r.connections() != n {
		time.Sleep(time.Millisecond) //nolint:forbidigo // polling a test fake, not flow control in the program
	}
}

func nextState(t *testing.T, r *rig) State {
	t.Helper()
	select {
	case st := <-r.s.States():
		return st
	case <-time.After(10 * time.Second):
		t.Fatal("no state change")
		return 0
	}
}

// launched is a rig whose page was launched the way deck does it: through Deliver.
func launched(t *testing.T) (*rig, *http.Cookie) {
	t.Helper()
	r := newRig(t)
	var address string
	if err := r.s.Deliver(func(a string) (func(), error) { address = a; return nil, nil }); err != nil {
		t.Fatal(err)
	}
	resp, err := r.cli.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if st := nextState(t, r); st != StateWaiting {
		t.Fatalf("a launch waits for the page: %d", st)
	}
	return r, resp.Cookies()[0]
}

func TestAConnectedPageIsOpenAndTheServerStopsTenSecondsAfterTheLastOneCloses(t *testing.T) {
	r, c := launched(t)
	closeStream := openStream(t, r, c)
	if st := nextState(t, r); st != StateOpen {
		t.Fatalf("%d", st)
	}
	r.clock.Advance(FirstPage + time.Minute)
	select {
	case <-r.s.Done():
		t.Fatal("a connected page keeps the server")
	default:
	}
	closeStream()
	waitConnections(t, r, 0)
	waitTimers(t, r.clock, 2)
	r.clock.Advance(Grace - time.Second)
	select {
	case <-r.s.Done():
		t.Fatal("the grace period is ten seconds")
	default:
	}
	r.clock.Advance(2 * time.Second)
	<-r.s.Done()
	if r.s.Final() != StateGone || nextState(t, r) != StateGone {
		t.Fatalf("the page went away: %d", r.s.Final())
	}
}

func TestAReloadWithinTheGracePeriodKeepsTheServer(t *testing.T) {
	r, c := launched(t)
	closeStream := openStream(t, r, c)
	nextState(t, r)
	closeStream()
	waitConnections(t, r, 0)
	waitTimers(t, r.clock, 2)
	r.clock.Advance(Grace - time.Second)
	again := openStream(t, r, c)
	waitConnections(t, r, 1)
	r.clock.Advance(time.Hour)
	select {
	case <-r.s.Done():
		t.Fatal("the page came back")
	default:
	}
	again()
}

func TestASecondPageKeepsTheServerWhenTheFirstCloses(t *testing.T) {
	r, c := launched(t)
	first, second := openStream(t, r, c), openStream(t, r, c)
	waitConnections(t, r, 2)
	first()
	waitConnections(t, r, 1)
	r.clock.Advance(time.Hour)
	select {
	case <-r.s.Done():
		t.Fatal("one page is still connected")
	default:
	}
	second()
}

func TestAPageThatNeverConnectsStopsTheServerAfterSixtySeconds(t *testing.T) {
	r, _ := launched(t)
	waitTimers(t, r.clock, 2)
	r.clock.Advance(FirstPage - time.Second)
	select {
	case <-r.s.Done():
		t.Fatal("the page has sixty seconds")
	default:
	}
	r.clock.Advance(2 * time.Second)
	<-r.s.Done()
	if r.s.Final() != StateNotOpened || nextState(t, r) != StateNotOpened {
		t.Fatalf("the page was not opened: %d", r.s.Final())
	}
}

func TestAnotherLaunchWhileAPageIsConnectedStartsNoClock(t *testing.T) {
	r, c := launched(t)
	closeStream := openStream(t, r, c)
	waitConnections(t, r, 1)
	if err := r.s.Deliver(func(string) (func(), error) { return nil, nil }); err != nil {
		t.Fatal(err)
	}
	r.clock.Advance(time.Hour)
	select {
	case <-r.s.Done():
		t.Fatal("a page is connected")
	default:
	}
	closeStream()
}

func TestTheEventStreamIsBehindTheGuardAndTheStaticScriptIsServed(t *testing.T) {
	r := newRig(t)
	if got := r.do("GET", "/events", nil, nil, nil); got.status != http.StatusForbidden {
		t.Fatalf("no session: %d", got.status)
	}
	c, _ := r.signedIn()
	req, _ := http.NewRequest("GET", r.base+"/events", nil)
	req.Host = "evil.example"
	req.AddCookie(c)
	if got := r.send(req); got.status != http.StatusForbidden {
		t.Fatalf("another Host: %d", got.status)
	}
	js := r.do("GET", "/static/events.js", c, nil, nil)
	if js.status != http.StatusOK || js.header.Get("Content-Type") != "text/javascript; charset=utf-8" {
		t.Fatalf("%d %s", js.status, js.header.Get("Content-Type"))
	}
	page := r.do("GET", "/", c, nil, nil).text
	if !strings.Contains(page, `src="/static/events.js"`) {
		t.Fatal("the page loads the script")
	}
}

// waitTimers waits, by state, until n timers are armed: the idle watcher's and the presence watcher's.
func waitTimers(t *testing.T, c *fakeClock, n int) {
	t.Helper()
	for c.Waiting() < n {
		time.Sleep(time.Millisecond) //nolint:forbidigo // polling a test fake, not flow control in the program
	}
}

func TestAtMostEightPagesHoldAStreamAndTheNinthIsRefusedUntilOneCloses(t *testing.T) {
	r, c := launched(t)
	var closers []func()
	for i := 0; i < maxStreams; i++ {
		closers = append(closers, openStream(t, r, c))
	}
	waitConnections(t, r, maxStreams)
	req, _ := http.NewRequest("GET", r.base+"/events", nil)
	req.AddCookie(c)
	if got := r.send(req); got.status != http.StatusTooManyRequests {
		t.Fatalf("the ninth stream: %d", got.status)
	}
	if r.connections() != maxStreams {
		t.Fatalf("a refused stream is not counted: %d", r.connections())
	}
	closers[0]()
	waitConnections(t, r, maxStreams-1)
	again := openStream(t, r, c)
	waitConnections(t, r, maxStreams)
	again()
	for _, c := range closers[1:] {
		c()
	}
	waitConnections(t, r, 0)
}

func TestClosingTheServerEndsALiveStream(t *testing.T) {
	r, c := launched(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", r.base+"/events", nil)
	req.AddCookie(c)
	resp, err := r.cli.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	br := bufio.NewReader(resp.Body)
	if _, err := br.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	waitConnections(t, r, 1)
	r.s.Close()
	rest := make(chan struct{})
	go func() { _, _ = io.ReadAll(br); close(rest) }()
	select {
	case <-rest:
	case <-time.After(10 * time.Second):
		t.Fatal("the stream outlived the server")
	}
	waitConnections(t, r, 0)
}

func TestAFastConnectThenDisconnectReportsWaitingThenOpenInOrder(t *testing.T) {
	r := newRig(t)
	var address string
	if err := r.s.Deliver(func(a string) (func(), error) { address = a; return nil, nil }); err != nil {
		t.Fatal(err)
	}
	resp, err := r.cli.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	closeStream := openStream(t, r, resp.Cookies()[0])
	closeStream()
	waitConnections(t, r, 0)
	if first, second := nextState(t, r), nextState(t, r); first != StateWaiting || second != StateOpen {
		t.Fatalf("%d then %d", first, second)
	}
}
