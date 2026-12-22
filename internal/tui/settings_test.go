package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"context"
	"errors"
	"strings"
	"testing"
)

func settingsModel(t *testing.T) (Model, *fakeCtl) {
	t.Helper()
	m, c := wideModel(t, 80)
	c.events = make(chan Event, 4)
	return m, c
}

func TestSOpensTheSettingsPageAndTheMenuKeepsRunning(t *testing.T) {
	m, c := settingsModel(t)
	m, cmd := press(m, "s")
	if cmd == nil || m.busy || m.message != "opening settings..." {
		t.Fatalf("busy=%v %q", m.busy, m.message)
	}
	if msg := cmd(); msg != (settingsOpenedMsg{}) || c.settingsOpens != 1 {
		t.Fatalf("%v %d", msg, c.settingsOpens)
	}
	if _, cmd := press(m, "j"); cmd != nil || m.busy {
		t.Fatal("the keys still work while the page is open")
	}
}

func TestABrowserThatDoesNotOpenIsReported(t *testing.T) {
	m, c := settingsModel(t)
	c.settingsErr = errors.New("no browser\x1b[2J")
	_, cmd := press(m, "s")
	next, _ := m.Update(cmd())
	got := next.(Model).message
	if !strings.Contains(got, "no browser") || strings.Contains(got, "\x1b") {
		t.Fatalf("%q", got)
	}
}

// asked puts a question on the screen and runs its arming message, as Bubble Tea does after the first draw.
func asked(t *testing.T, m Model, prompt string, answers *[]bool) Model {
	t.Helper()
	ev := Event{Prompt: prompt, Answer: func(allow bool) string { *answers = append(*answers, allow); return "answered" }}
	next, cmd := m.Update(settingsEventMsg(ev))
	if cmd == nil {
		t.Fatal("a question schedules its arming")
	}
	return next.(Model)
}

func armed(m Model) Model {
	next, _ := m.Update(armMsg{seq: m.askSeq})
	return next.(Model)
}

func TestTheQuestionIsAModalThatWrapsAllOfItsText(t *testing.T) {
	m, _ := settingsModel(t)
	m.width = 40
	var answers []bool
	long := "Allow command for Run: " + strings.Repeat("\"argument-number-one\" ", 6) + "? [y/N]"
	m = asked(t, m, long, &answers)
	out := viewText(m)
	if strings.Contains(out, "SonarQube") || strings.Contains(out, "filter") {
		t.Fatalf("the modal is alone on the screen:\n%s", out)
	}
	for _, line := range strings.Split(out, "\n") {
		if n := len([]rune(line)); n > 40 {
			t.Errorf("a line is %d columns: %q", n, line)
		}
	}
	squeezed := strings.Join(strings.Fields(out), " ")
	for _, word := range strings.Fields(long) {
		if !strings.Contains(squeezed, word) {
			t.Fatalf("%q was cut off:\n%s", word, out)
		}
	}
	if !strings.Contains(out, "y Allow") || !strings.Contains(out, "n/Esc Refuse") {
		t.Fatalf("%s", out)
	}
}

func TestOnlyYNAndEscAnswerTheModal(t *testing.T) {
	for key, want := range map[string]bool{"y": true, "n": false, "esc": false} {
		m, _ := settingsModel(t)
		var answers []bool
		m = armed(asked(t, m, "Allow command for A: \"x\"? [y/N]", &answers))
		m, _ = press(m, key)
		if len(answers) != 1 || answers[0] != want || m.askingSettings() {
			t.Errorf("%s: %v", key, answers)
		}
	}
	m, _ := settingsModel(t)
	var answers []bool
	m = armed(asked(t, m, "Allow? [y/N]", &answers))
	for _, other := range []string{"enter", "q", "j", "Y", "N", "space", "tab", "?", "e", "1", "/"} {
		m, _ = press(m, other)
	}
	if len(answers) != 0 || !m.askingSettings() || m.quitting {
		t.Fatalf("other keys do nothing: %v", answers)
	}
}

func TestKeysBeforeTheModalWasDrawnAreIgnored(t *testing.T) {
	m, _ := settingsModel(t)
	var answers []bool
	m = asked(t, m, "Allow? [y/N]", &answers)
	m, _ = press(m, "y", "n", "esc")
	if len(answers) != 0 || !m.askingSettings() {
		t.Fatalf("a key typed for something else answered the question: %v", answers)
	}
	m = armed(m)
	press(m, "y")
	if len(answers) != 1 || !answers[0] {
		t.Fatalf("%v", answers)
	}
}

func TestAHeldKeyDoesNotAnswerTheModal(t *testing.T) {
	m, _ := settingsModel(t)
	var answers []bool
	m = armed(asked(t, m, "Allow? [y/N]", &answers))
	next, _ := m.Update(tea.KeyPressMsg{Code: 'y', Text: "y", IsRepeat: true})
	if len(answers) != 0 || !next.(Model).askingSettings() {
		t.Fatalf("%v", answers)
	}
	m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	if len(answers) != 1 {
		t.Fatalf("the same key, not held, answers: %v", answers)
	}
}

func TestTheNextQuestionWaitsForItsOwnFirstDraw(t *testing.T) {
	m, _ := settingsModel(t)
	var answers []bool
	m = armed(asked(t, m, "first? [y/N]", &answers))
	m = asked(t, m, "second? [y/N]", &answers)
	if !strings.Contains(viewText(m), "1 more waiting") {
		t.Fatalf("%s", viewText(m))
	}
	next, cmd := m.Update(key("y"))
	m = next.(Model)
	if len(answers) != 1 || cmd == nil || !strings.Contains(viewText(m), "second?") {
		t.Fatalf("%v", answers)
	}
	press(m, "y") // a second y pressed at once, before the second question was drawn
	if len(answers) != 1 {
		t.Fatalf("a repeated y answered the next question unseen: %v", answers)
	}
	m, _ = press(armed(m), "n")
	if len(answers) != 2 || answers[1] || m.askingSettings() {
		t.Fatalf("%v", answers)
	}
}

func TestCtrlCStillQuitsAndAnswersNothing(t *testing.T) {
	m, _ := settingsModel(t)
	var answers []bool
	m = armed(asked(t, m, "Allow? [y/N]", &answers))
	m, cmd := press(m, "ctrl+c")
	if !m.quitting || cmd == nil || len(answers) != 0 {
		t.Fatalf("quitting=%v answers=%v", m.quitting, answers)
	}
}

func TestTheMouseDoesNothingWhileACommandQuestionWaits(t *testing.T) {
	m, _ := mouseModel(t)
	y := rowY(t, m, 1)
	var answers []bool
	m = armed(asked(t, m, "Allow? [y/N]", &answers))
	for _, at := range [][2]int{{3, y}, {0, 0}, {3, 5}, {10, 20}, {75, 39}} {
		if next, cmd := m.Update(click(at[0], at[1])); cmd != nil || next.(Model).cursor != 0 || len(answers) != 0 || next.(Model).help {
			t.Fatalf("a click at %v did something", at)
		}
	}
	if next, _ := m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown}); next.(Model).cursor != 0 {
		t.Fatal("the wheel moved the menu behind the modal")
	}
}

func TestASaveFromThePageReloadsTheMenuLikeAnEdit(t *testing.T) {
	m, c := settingsModel(t)
	next, cmd := m.Update(settingsEventMsg(Event{}))
	got := next.(Model)
	if c.reloads != 1 || cmd == nil || !strings.Contains(got.message, "reloaded") {
		t.Fatalf("reloads=%d %q", c.reloads, got.message)
	}
	c.reloadErr = errors.New("bad\x1b[2J")
	next, _ = m.Update(settingsEventMsg(Event{}))
	if msg := next.(Model).message; !strings.Contains(msg, "could not be reloaded") || strings.Contains(msg, "\x1b") {
		t.Fatalf("%q", msg)
	}
}

func TestEventsAreWaitedForOnlyWhenThereIsAChannel(t *testing.T) {
	m, c := settingsModel(t)
	if waitForSettings(c) == nil {
		t.Fatal("a channel is waited on")
	}
	c.events = nil
	if waitForSettings(c) != nil {
		t.Fatal("no channel, nothing to wait for")
	}
	c.events = make(chan Event, 1)
	c.events <- Event{Prompt: "p"}
	if msg := waitForSettings(c)(); Event(msg.(settingsEventMsg)).Prompt != "p" {
		t.Fatal("the event arrives as a message")
	}
	_ = m
	_ = context.Background
}

// delays records the wait each question asks for, with no real clock: the test decides when the wait is over.
type delays struct{ got []time.Duration }

func (d *delays) tick(after time.Duration, fn func(time.Time) tea.Msg) tea.Cmd {
	d.got = append(d.got, after)
	return func() tea.Msg { return fn(time.Time{}) }
}

func TestAQuestionArmsThreeHundredMillisecondsAfterItIsFirstDrawn(t *testing.T) {
	m, _ := settingsModel(t)
	var d delays
	m.armTick = d.tick
	var answers []bool
	m = asked(t, m, "Allow? [y/N]", &answers)
	if len(d.got) != 1 || d.got[0] != 300*time.Millisecond {
		t.Fatalf("%v", d.got)
	}
	m, _ = press(m, "y")
	if len(answers) != 0 {
		t.Fatal("a key before the wait is over did nothing")
	}
	m = armed(m)
	m, _ = press(m, "y")
	if len(answers) != 1 {
		t.Fatal("after the wait the key counts")
	}
}

func TestAnEarlierQuestionsWaitDoesNotArmTheNextOne(t *testing.T) {
	m, _ := settingsModel(t)
	var d delays
	m.armTick = d.tick
	var answers []bool
	m = asked(t, m, "first? [y/N]", &answers)
	firstSeq := m.askSeq
	m = armed(m)
	m = asked(t, m, "second? [y/N]", &answers)
	m, _ = press(m, "y") // answers the first
	if len(answers) != 1 || len(d.got) != 2 {
		t.Fatalf("%v %v", answers, d.got)
	}
	next, _ := m.Update(armMsg{seq: firstSeq}) // the first question's timer fires late
	if next.(Model).armed {
		t.Fatal("a stale timer armed the next question")
	}
	m, _ = press(next.(Model), "y")
	if len(answers) != 1 {
		t.Fatalf("a held key answered the next question unseen: %v", answers)
	}
	m, _ = press(armed(m), "n")
	if len(answers) != 2 {
		t.Fatalf("%v", answers)
	}
}

func TestTheStatusLineFollowsTheRealStateOfTheSettingsPage(t *testing.T) {
	m, _ := settingsModel(t)
	m, _ = press(m, "s")
	if m.message != "opening settings..." {
		t.Fatalf("between launch and the first connection: %q", m.message)
	}
	for _, c := range []struct {
		st   PageState
		want string
	}{
		{PageOpen, "settings open"},
		{PageGone, ""},
		{PageWaiting, "opening settings..."},
		{PageNotOpened, "settings page was not opened; press s to try again"},
	} {
		next, _ := m.Update(settingsEventMsg(Event{Page: c.st}))
		m = next.(Model)
		if m.message != c.want {
			t.Errorf("state %d: %q, want %q", c.st, m.message, c.want)
		}
	}
}

func TestAPageStateNeverHidesAnErrorOrAnotherResult(t *testing.T) {
	m, _ := settingsModel(t)
	m.message = "error: boom"
	next, _ := m.Update(settingsEventMsg(Event{Page: PageGone}))
	if next.(Model).message != "error: boom" {
		t.Fatalf("%q", next.(Model).message)
	}
}

func TestALongStatusMessageIsShownWholeInAModalThatEscCloses(t *testing.T) {
	m, c := settingsModel(t)
	long := "Could not open your browser. The settings page is at http://localhost:41234/s/" + strings.Repeat("abcd", 20) + ", copied to the clipboard; it works once."
	c.settingsErr = errors.New(long)
	m.width = 60
	_, cmd := press(m, "s")
	next, _ := m.Update(cmd())
	m = next.(Model)
	m.width = 60
	out := viewText(m)
	flat := strings.ReplaceAll(strings.ReplaceAll(out, "\n", ""), " ", "")
	if !strings.Contains(flat, strings.ReplaceAll(long, " ", "")) || !strings.Contains(out, "esc closes") {
		t.Fatalf("the whole message is on the screen:\n%s", out)
	}
	m, _ = press(m, "esc")
	if strings.Contains(viewText(m), "esc closes") {
		t.Fatal("esc closes the message")
	}
}

func TestAShortStatusMessageIsWrappedNotCut(t *testing.T) {
	m, _ := settingsModel(t)
	m.width = 40
	m.message = "this message is longer than forty columns but fits in three lines"
	out := strings.ReplaceAll(viewText(m), "\n", " ")
	if !strings.Contains(out, "three lines") {
		t.Fatalf("%s", out)
	}
}

func TestOpeningAnEntryThatNeedsALoginAsksFirstAndTheAnswerOpensIt(t *testing.T) {
	for _, yes := range []bool{true, false} {
		m, c := newModel(t)
		var answered []bool
		c.offerRow = 1
		c.offer = &Event{Prompt: "Headlamp asks for a token. Use the headlamp service account (headlamp namespace, c1) for it from now on? y/n",
			Title: "Sign in to Headlamp", Yes: "Use it", No: "Open without a login", OpenName: c.rows[1].Name,
			Answer: func(allow bool) string { answered = append(answered, allow); return "answered" }}
		m = askedModel(t, m, c)
		answer := "n"
		if yes {
			answer = "y"
		}
		m, cmd := press(m, answer)
		if len(answered) != 1 || answered[0] != yes || len(m.asks) != 0 || cmd == nil || !m.busy {
			t.Fatalf("yes=%v answered=%v asks=%d busy=%v", yes, answered, len(m.asks), m.busy)
		}
		cmd()
		if len(c.opened) != 1 || c.opened[0] != 1 {
			t.Fatalf("the answer opens the entry: %v", c.opened)
		}
	}
}

// askedModel presses enter on the second row, checks that the question is on screen and nothing opened, and arms it.
func askedModel(t *testing.T, m Model, c *fakeCtl) Model {
	t.Helper()
	m, _ = press(m, "j")
	m, cmd := press(m, "enter")
	if len(m.asks) != 1 || m.busy || len(c.opened) != 0 || cmd == nil {
		t.Fatalf("it asks and does not open yet: asks=%d busy=%v opened=%v", len(m.asks), m.busy, c.opened)
	}
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "Sign in to Headlamp") || !strings.Contains(view, "Use it") || !strings.Contains(view, "from now on? y/n") {
		t.Fatalf("the question is on screen:\n%s", view)
	}
	next, _ := m.Update(armMsg{seq: m.askSeq})
	return next.(Model)
}

func TestAKeyBeforeTheLoginQuestionIsDrawnAnswersNothing(t *testing.T) {
	m, c := newModel(t)
	c.offerRow = 0
	c.offer = &Event{Prompt: "q? y/n", OpenName: c.rows[0].Name, Answer: func(bool) string { t.Fatal("answered by a stray key"); return "" }}
	m, _ = press(m, "enter")
	m, _ = press(m, "y")
	if len(m.asks) != 1 {
		t.Fatal("a held key must not answer")
	}
}
