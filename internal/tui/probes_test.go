package tui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/kubemoot/kubectl-deck/internal/keys"
	"github.com/kubemoot/kubectl-deck/internal/menu"
)

const (
	lineEndpoints = "endpoints: 1 of 2 ready (1 serving, 0 terminating)"
	rowAlpha      = "alpha"
	rowDelta      = "delta"
)

// probeCtl is a controller that also reads the pods behind a forward. A read waits until release is closed or its
// context ends, and records how it ended.
type probeCtl struct {
	*fakeCtl
	mu    sync.Mutex
	reads []int
	lines []string
	// headline is the readiness line of the status line.
	headline string
	err      error
	block    bool
	ctxs     []context.Context
	release  chan struct{}
	waits    []time.Duration
}

func (c *probeCtl) Probes(ctx context.Context, i int, _ menu.Row) (PodReport, error) {
	c.mu.Lock()
	c.reads, c.ctxs = append(c.reads, i), append(c.ctxs, ctx)
	block, release := c.block, c.release
	c.mu.Unlock()
	if block {
		select {
		case <-release:
		case <-ctx.Done():
			return PodReport{}, ctx.Err()
		}
	}
	return PodReport{Headline: c.headline, Lines: c.lines}, c.err
}

func (c *probeCtl) readCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.reads)
}

// probeModel is a wide model of two forwards and a link, whose debounce is captured: the ticks it starts are collected, and
// the test delivers them.
func probeModel(t *testing.T) (Model, *probeCtl, *[]tea.Msg) {
	t.Helper()
	rs := append(rows(), menu.Row{Name: rowDelta, Kind: "forward", Group: "tools", Openable: true, Target: "mon/svc/d", RemotePort: "80"})
	c := &probeCtl{fakeCtl: &fakeCtl{rows: rs, changes: make(chan struct{}, 1)}, lines: []string{lineEndpoints, "readiness: GET /healthz :8080 every 10s"}, release: make(chan struct{})}
	m := New(context.Background(), c).WithOptions(Options{Banner: false})
	var ticks []tea.Msg
	captureTicks(m, c, &ticks)
	return sized(m, 130, 40), c, &ticks
}

// captureTicks collects the ticks the model starts, so the test delivers them.
func captureTicks(m Model, c *probeCtl, ticks *[]tea.Msg) {
	m.probes.tick = func(d time.Duration, f func(time.Time) tea.Msg) tea.Cmd {
		c.waits = append(c.waits, d)
		*ticks = append(*ticks, f(time.Time{}))
		return nil
	}
}

// deliver hands a message to the model and returns the model and the command it started.
func deliver(m Model, msg tea.Msg) (Model, tea.Cmd) {
	next, cmd := m.Update(msg)
	return next.(Model), cmd
}

// loadFirst selects the first forward, fires its debounce and runs the read to its end.
func loadFirst(t *testing.T, m Model, ticks *[]tea.Msg) Model {
	t.Helper()
	if len(*ticks) == 0 {
		t.Fatal("selecting a forward starts its debounce")
	}
	m, cmd := deliver(m, (*ticks)[len(*ticks)-1])
	if cmd == nil {
		t.Fatal("the debounce ends in a read")
	}
	m, _ = deliver(m, cmd())
	return m
}

func TestAForwardSelectionReadsNothingUntilItsDebounceEnds(t *testing.T) {
	m, c, ticks := probeModel(t)
	for range 3 { // beta and gamma are links, then delta
		m, _ = deliver(m, tea.KeyPressMsg{Code: 'j', Text: "j"})
	}
	if c.readCount() != 0 || len(*ticks) != 2 {
		t.Fatalf("reads %d ticks %d: moving reads nothing, the first row and delta start a debounce each and the link none", c.readCount(), len(*ticks))
	}
	if !strings.Contains(viewText(m), rowDelta) {
		t.Fatal("delta is on screen")
	}
}

func TestTheDebounceReadsThePodsAndThePaneShowsThem(t *testing.T) {
	m, c, ticks := probeModel(t)
	m, _ = deliver(m, tea.KeyPressMsg{Code: 'j', Text: "j"})
	m, _ = deliver(m, tea.KeyPressMsg{Code: 'k', Text: "k"}) // back on alpha
	m, cmd := deliver(m, (*ticks)[len(*ticks)-1])
	if cmd == nil {
		t.Fatal("a read starts")
	}
	if !strings.Contains(viewText(m), "reading the pods...") {
		t.Fatalf("the pane says it is reading:\n%s", viewText(m))
	}
	m, _ = deliver(m, cmd())
	out := viewText(m)
	for _, want := range []string{lineEndpoints, "readiness: GET /healthz :8080 every 10s"} {
		if !strings.Contains(out, want) {
			t.Errorf("the pane lacks %q:\n%s", want, out)
		}
	}
	if c.readCount() != 1 || c.reads[0] != 0 {
		t.Fatalf("%v", c.reads)
	}
}

func TestAnEntrySelectedAgainWithinTheTTLWaitsForItsExpiryAndAfterItIsReadAfterTheDebounce(t *testing.T) {
	m, c, ticks := probeModel(t)
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	m.probes.now = func() time.Time { return now }
	m = loadFirst(t, m, ticks)
	m, _ = deliver(m, tea.KeyPressMsg{Code: 'j', Text: "j"})
	m, _ = deliver(m, tea.KeyPressMsg{Code: 'k', Text: "k"})
	if got := c.waits[len(c.waits)-1]; got != probeTTL {
		t.Fatalf("a fresh read is kept, and waits out its TTL: %v", got)
	}
	now = now.Add(probeTTL + time.Second)
	m, _ = deliver(m, tea.KeyPressMsg{Code: 'j', Text: "j"})
	_, _ = deliver(m, tea.KeyPressMsg{Code: 'k', Text: "k"})
	if got := c.waits[len(c.waits)-1]; got != probeDebounce {
		t.Fatalf("an old read is read again after the debounce: %v", got)
	}
	if c.readCount() != 1 {
		t.Fatalf("reads %d", c.readCount())
	}
}

func TestTheRefreshKeyReadsTheSelectedForwardAtOnce(t *testing.T) {
	m, c, ticks := probeModel(t)
	m = loadFirst(t, m, ticks)
	m, cmd := deliver(m, key(keys.Refresh))
	if cmd == nil {
		t.Fatal("r starts the check and the read")
	}
	next, _ := m.Update(cmd())
	_ = next
	if c.readCount() < 1 {
		t.Fatalf("%v", c.reads)
	}
}

func TestMovingTheSelectionCancelsTheReadInFlightAndDropsItsAnswer(t *testing.T) {
	m, c, ticks := probeModel(t)
	c.block = true
	m, _ = deliver(m, tea.KeyPressMsg{Code: 'j', Text: "j"})
	m, _ = deliver(m, tea.KeyPressMsg{Code: 'k', Text: "k"})
	m, cmd := deliver(m, (*ticks)[len(*ticks)-1])
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	for c.readCount() == 0 {
		time.Sleep(time.Millisecond) //nolint:forbidigo // the read runs in another goroutine; this waits for it to start, never as flow control
	}
	m, _ = deliver(m, tea.KeyPressMsg{Code: 'j', Text: "j"})
	late := <-done
	if err := c.ctxs[0].Err(); !errors.Is(err, context.Canceled) {
		t.Fatalf("the read's context ends when the selection moves: %v", err)
	}
	m, _ = deliver(m, late)
	if strings.Contains(viewText(m), "could not be read") {
		t.Fatalf("a cancelled read leaves no error behind:\n%s", viewText(m))
	}
}

func TestAStaleDebounceStartsNoRead(t *testing.T) {
	m, c, ticks := probeModel(t)
	for range 3 { // delta
		m, _ = deliver(m, tea.KeyPressMsg{Code: 'j', Text: "j"})
	}
	for range 3 { // alpha again
		m, _ = deliver(m, tea.KeyPressMsg{Code: 'k', Text: "k"})
	}
	_, cmd := deliver(m, (*ticks)[0]) // the first tick is from an older selection
	if cmd != nil || c.readCount() != 0 {
		t.Fatal("a debounce from a selection that has moved on reads nothing")
	}
}

func TestAReadThatFailsShowsOnePlainLine(t *testing.T) {
	m, c, ticks := probeModel(t)
	c.err = errors.New("cannot list pods: your account is not allowed to do this (Forbidden)")
	m = loadFirst(t, m, ticks)
	if out := viewText(m); !strings.Contains(out, "pods: could not be read: cannot list pods") {
		t.Fatalf("%s", out)
	}
}

func TestPaneLinesFromTheClusterAreCleanedAgain(t *testing.T) {
	m, c, ticks := probeModel(t)
	c.lines = []string{"event: Readiness\x1b[2J probe\nfailed"}
	m = loadFirst(t, m, ticks)
	if out := m.View().Content; strings.Contains(out, "\x1b[2J") {
		t.Fatalf("%q", out)
	}
}

func TestAControllerWithoutAReaderShowsNothingAndStartsNothing(t *testing.T) {
	m, _ := newModel(t)
	m = sized(m, 130, 40)
	m, cmd := deliver(m, tea.KeyPressMsg{Code: 'j', Text: "j"})
	if m.selectedProbeKey() != "" || strings.Contains(viewText(m), "reading the pods") {
		t.Fatal("no reader, no pane lines")
	}
	_ = cmd
}

func TestSwitchingContextForgetsWhatWasRead(t *testing.T) {
	m, c, ticks := probeModel(t)
	m = loadFirst(t, m, ticks)
	if len(m.probes.entries) == 0 {
		t.Fatal("a read is kept")
	}
	next, _ := m.switched(switchedMsg{})
	if len(next.(Model).probes.entries) != 0 || c.readCount() != 1 {
		t.Fatal("another context has other pods")
	}
}

func TestANarrowScreenHasNoPaneAndReadsTheSelectedForwardForItsStatusLine(t *testing.T) {
	m, c, ticks := probeModel(t)
	*ticks = nil
	m = sized(m, splitMinWidth-1, 40)
	m, _ = deliver(m, tea.KeyPressMsg{Code: 'j', Text: "j"})
	m, _ = deliver(m, tea.KeyPressMsg{Code: 'k', Text: "k"})
	if len(*ticks) == 0 {
		t.Fatal("a narrow screen starts the debounce of the selected forward")
	}
	m = loadFirst(t, m, ticks)
	if out := viewText(m); c.readCount() != 1 || strings.Contains(out, lineEndpoints) {
		t.Fatalf("reads %d, and no pane:\n%s", c.readCount(), out)
	}
}

func TestTheReadStartsAgainWhenItsStateExpiresWhileTheEntryStaysSelected(t *testing.T) {
	m, c, ticks := probeModel(t)
	m = loadFirst(t, m, ticks)
	if got := c.waits[len(c.waits)-1]; got != probeTTL {
		t.Fatalf("the load arms its own expiry: %v", got)
	}
	m, cmd := deliver(m, (*ticks)[len(*ticks)-1])
	if cmd == nil {
		t.Fatal("the entry is still selected, so it is read again")
	}
	m, _ = deliver(m, cmd())
	if c.readCount() != 2 || len(c.waits) < 3 {
		t.Fatalf("reads %d, waits %v: the second read arms the next expiry", c.readCount(), c.waits)
	}
	_ = m
}

func TestAnExpiryOfAnEntryThatIsNoLongerSelectedReadsNothing(t *testing.T) {
	m, c, ticks := probeModel(t)
	m = loadFirst(t, m, ticks)
	expiry := (*ticks)[len(*ticks)-1]
	m, _ = deliver(m, tea.KeyPressMsg{Code: 'j', Text: "j"})
	_, cmd := deliver(m, expiry)
	if cmd != nil || c.readCount() != 1 {
		t.Fatal("no read for an entry the selection left")
	}
}

func TestSelectingAFreshEntryAgainSchedulesItsExpiryForTheRestOfTheTTL(t *testing.T) {
	m, c, ticks := probeModel(t)
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	m.probes.now = func() time.Time { return now }
	m = loadFirst(t, m, ticks)
	now = now.Add(5 * time.Second)
	m, _ = deliver(m, tea.KeyPressMsg{Code: 'j', Text: "j"})
	_, _ = deliver(m, tea.KeyPressMsg{Code: 'k', Text: "k"})
	if got := c.waits[len(c.waits)-1]; got != probeTTL-5*time.Second {
		t.Fatalf("%v", got)
	}
}

// movingCtl answers every read with ErrRowMoved, as a controller does when the list was reordered after the debounce.
type movingCtl struct{ *probeCtl }

func (c movingCtl) Probes(context.Context, int, menu.Row) (PodReport, error) {
	return PodReport{}, ErrRowMoved
}

func TestARowThatMovedPaintsNothingAndIsLookedAtAgain(t *testing.T) {
	m, c, ticks := probeModel(t)
	m.ctl = movingCtl{c}
	m, _ = deliver(m, tea.KeyPressMsg{Code: 'j', Text: "j"})
	m, _ = deliver(m, tea.KeyPressMsg{Code: 'k', Text: "k"})
	before := len(*ticks)
	m, cmd := deliver(m, (*ticks)[before-1])
	m, _ = deliver(m, cmd())
	if strings.Contains(viewText(m), lineEndpoints) || strings.Contains(viewText(m), "could not be read") {
		t.Fatalf("a moved row paints nothing:\n%s", viewText(m))
	}
	if len(m.probes.entries) != 0 {
		t.Fatal("the moved row's entry is forgotten")
	}
	m, _ = deliver(m, tickMsg{})
	if len(*ticks) != before+1 {
		t.Fatalf("the selection is looked at again: %d ticks, before %d", len(*ticks), before)
	}
	_ = m
}

func TestTwoEntriesOfOneNameInDifferentNamespacesKeepSeparateReads(t *testing.T) {
	rs := []menu.Row{
		{Name: rowAlpha, Kind: "forward", Openable: true, Target: "mon/svc/a", RemotePort: "80"},
		{Name: rowAlpha, Kind: "forward", Openable: true, Target: "other/svc/a", RemotePort: "80"},
	}
	c := &probeCtl{fakeCtl: &fakeCtl{rows: rs, changes: make(chan struct{}, 1)}, lines: []string{lineEndpoints}, release: make(chan struct{})}
	m := New(context.Background(), c).WithOptions(Options{Banner: false})
	var ticks []tea.Msg
	m.probes.tick = func(_ time.Duration, f func(time.Time) tea.Msg) tea.Cmd {
		ticks = append(ticks, f(time.Time{}))
		return nil
	}
	m = loadFirst(t, sized(m, 130, 40), &ticks)
	if !strings.Contains(viewText(m), lineEndpoints) {
		t.Fatal("the first entry shows its read")
	}
	m, _ = deliver(m, tea.KeyPressMsg{Code: 'j', Text: "j"})
	if strings.Contains(viewText(m), lineEndpoints) || len(m.probes.entries) != 1 {
		t.Fatalf("the second entry must not show the first one's read:\n%s", viewText(m))
	}
	if ProbeKey(rs[0]) == ProbeKey(rs[1]) {
		t.Fatal("the key tells the namespaces apart")
	}
}
