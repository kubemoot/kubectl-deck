package tui

import (
	"context"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/kubemoot/kubectl-deck/internal/safego"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

const (
	promptTitle  = "Command"
	promptLead   = "kubectl deck "
	maxCommand   = 256
	runningLine  = "running... esc stops it"
	noPromptText = "this menu has no command prompt"
	promptEdits  = "ctrl+u clears, ctrl+w deletes a word, home/end move"
	promptWhat   = "a deck command, as after kubectl deck: "
	promptSwap   = "; type another of them to replace the line"
)

// The keys that edit the prompt's line.
const (
	keyClearLine  = "ctrl+u"
	keyDeleteWord = "ctrl+w"
)

// PromptCommands are the subcommands the prompt runs.
var PromptCommands = []string{"open", "routes", "status", "annotate", "stop", "doctor"}

// Words the panels share.
const (
	keyBackspace = "backspace"
	wordCancel   = "Cancel"
	wordClose    = "Close"
)

// CommandOutput is what a command of the prompt printed; Failed is its error, or "".
type CommandOutput struct {
	Lines  []string
	Failed string
}

// CommandRunner is the part of a controller that runs command lines. A controller without it has no prompt.
type CommandRunner interface {
	RunCommand(ctx context.Context, line string) CommandOutput
	// AnnotateLine is the command that shows the annotations of the entry at position i, or why it has none.
	AnnotateLine(i int) (string, error)
}

// promptView is the line being typed; at is the place in the history, len(history) when typing a new line. back is how
// many runes follow the cursor, and filled the text the line was opened with, until it is replaced.
type promptView struct {
	text   string
	at     int
	back   int
	filled string
}

// split cuts the line at the cursor.
func (v promptView) split() (before, after []rune) {
	r := []rune(v.text)
	i := len(r) - min(v.back, len(r))
	return r[:i:i], r[i:]
}

// insert puts typed text at the cursor, when the line stays short enough.
func (v promptView) insert(text string) promptView {
	before, after := v.split()
	if len(before)+len(after)+len([]rune(text)) <= maxCommand {
		v.text = string(before) + text + string(after)
	}
	return v.replaceFilled(false)
}

// replaceFilled drops the filled line when what was typed after it starts another command: the command word followed by
// a space, or on enter the word alone.
func (v promptView) replaceFilled(entered bool) promptView {
	typed, ok := strings.CutPrefix(v.text, v.filled)
	if v.filled == "" || !ok {
		return v
	}
	word, _, spaced := strings.Cut(typed, " ")
	if (spaced || entered) && slices.Contains(PromptCommands, word) {
		v.text, v.filled = typed, ""
	}
	return v
}

// edit applies a key that deletes or moves; other keys change nothing.
func (v promptView) edit(k string) promptView {
	before, after := v.split()
	switch k {
	case keyBackspace:
		if len(before) > 0 {
			v.text = string(before[:len(before)-1]) + string(after)
		}
	case keyDeleteWord:
		kept := strings.TrimRight(string(before), " ")
		v.text = kept[:strings.LastIndex(kept, " ")+1] + string(after)
	case keyClearLine:
		v.text, v.back = "", 0
	case keyHome:
		v.back = len([]rune(v.text))
	case keyEnd:
		v.back = 0
	}
	return v
}

// outputView is the panel of a command's output.
type outputView struct {
	line    string
	lines   []string
	top     int
	seq     int
	running bool
	cancel  context.CancelFunc
}

// commandMsg delivers the output of the command with the sequence number.
type commandMsg struct {
	seq int
	out CommandOutput
}

// openPrompt opens the prompt, filled with an open of the selected entry.
func (m Model) openPrompt() (tea.Model, tea.Cmd) {
	if _, ok := m.ctl.(CommandRunner); !ok {
		m.message = noPromptText
		return m, nil
	}
	m.prompt = &promptView{at: len(m.history)}
	if i := m.current(); i >= 0 {
		m.prompt.text = openLine(m.rows[i].Name)
		m.prompt.filled = m.prompt.text
	}
	return m, nil
}

// openLine is the line that opens the entry, ready for flags; a name that starts with a dash goes after --, so it is
// not read as one.
func openLine(name string) string { return commandLine("open", name) + " " }

// commandLine is the line that runs the command on the entry.
func commandLine(command, name string) string {
	if strings.HasPrefix(name, "-") {
		return command + " -- " + quoteArg(name)
	}
	return command + " " + quoteArg(name)
}

// doctorSelected says why the page of the selected entry does not load.
func (m Model) doctorSelected() (tea.Model, tea.Cmd) {
	r, ok := m.ctl.(CommandRunner)
	i := m.current()
	if !ok || i < 0 {
		m.message = noPromptText
		return m, nil
	}
	return m.runLine(r, commandLine("doctor", m.rows[i].Name))
}

// quoteArg writes a name as one argument of the prompt.
func quoteArg(name string) string {
	if !strings.ContainsAny(name, " \t\"'") {
		return name
	}
	if strings.Contains(name, `"`) {
		return "'" + name + "'"
	}
	return `"` + name + `"`
}

// annotateSelected shows the annotations of the selected entry's Service.
func (m Model) annotateSelected() (tea.Model, tea.Cmd) {
	r, ok := m.ctl.(CommandRunner)
	i := m.current()
	if !ok || i < 0 {
		return m, nil
	}
	line, err := r.AnnotateLine(i)
	if err != nil {
		m.message = sanitize.Clean(err.Error())
		return m, nil
	}
	return m.runLine(r, line)
}

// runLine runs the line in a command and opens the panel that will show what it printed.
func (m Model) runLine(r CommandRunner, line string) (tea.Model, tea.Cmd) {
	ctx, cancel := context.WithCancel(m.ctx)
	m.commandSeq++
	seq := m.commandSeq
	m.output = &outputView{line: line, seq: seq, running: true, cancel: cancel}
	return m, tea.Cmd(safego.Cmd(func() tea.Msg {
		return commandMsg{seq: seq, out: r.RunCommand(ctx, line)}
	}, func(error) tea.Msg {
		return commandMsg{seq: seq, out: CommandOutput{Failed: "the command failed"}}
	}))
}

// gotCommand takes the output of a command. It is dropped when its panel was closed meanwhile.
func (m Model) gotCommand(msg commandMsg) Model {
	m.rows = m.ctl.Rows()
	if m.output == nil || m.output.seq != msg.seq {
		return m
	}
	v := *m.output
	v.running = false
	v.cancel()
	for _, l := range msg.out.Lines {
		v.lines = append(v.lines, sanitize.Clean(l))
	}
	if msg.out.Failed != "" {
		v.lines = append(v.lines, errorPrefix+sanitize.Clean(msg.out.Failed))
	}
	if len(v.lines) == 0 {
		v.lines = []string{"(no output)"}
	}
	m.output = &v
	return m
}

// promptKey handles a key while the prompt has the screen.
func (m Model) promptKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	v := *m.prompt
	switch k := msg.String(); k {
	case keyCtrlC:
		m.prompt, m.quitting = nil, true
		return m, tea.Quit
	case keyEsc:
		m.prompt = nil
		return m, nil
	case keyEnter:
		return m.submitPrompt()
	case keyUp, keyDown:
		v = m.historyStep(v, k)
	case keyBackspace, keyDeleteWord, keyClearLine, keyHome, keyEnd:
		v = v.edit(k)
	default:
		v = v.insert(sanitize.Clean(msg.Key().Text))
	}
	m.prompt = &v
	return m, nil
}

// historyStep moves through the lines run before; past the newest is an empty line.
func (m Model) historyStep(v promptView, k string) promptView {
	step := 1
	if k == keyUp {
		step = -1
	}
	v.at = max(0, min(v.at+step, len(m.history)))
	v.text, v.back, v.filled = "", 0, ""
	if v.at < len(m.history) {
		v.text = m.history[v.at]
	}
	return v
}

func (m Model) submitPrompt() (tea.Model, tea.Cmd) {
	line := strings.TrimSpace(m.prompt.replaceFilled(true).text)
	m.prompt = nil
	r, ok := m.ctl.(CommandRunner)
	if line == "" || !ok {
		return m, nil
	}
	if len(m.history) == 0 || m.history[len(m.history)-1] != line {
		m.history = append(slices.Clone(m.history), line)
	}
	return m.runLine(r, line)
}

// hasPanel says whether the details, the command prompt or the output of a command is open.
func (m Model) hasPanel() bool { return m.details != nil || m.prompt != nil || m.output != nil }

// panelKey sends a key to the open panel: the details of an entry, the command prompt or the output of a command.
func (m Model) panelKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case m.details != nil:
		return m.detailsKey(msg.String())
	case m.prompt != nil:
		return m.promptKey(msg)
	}
	return m.outputKey(msg.String())
}

// commandEnded takes the output of a line run in the prompt, or the end of a command entry.
func (m Model) commandEnded(msg tea.Msg) Model {
	switch msg := msg.(type) {
	case commandMsg:
		return m.gotCommand(msg)
	case commandDoneMsg:
		m.busy = false
		m.message = doneText(msg.err)
	}
	return m
}

func (m Model) promptPanel() panelSpec {
	before, after := m.prompt.split()
	hint := promptWhat + strings.Join(PromptCommands, ", ") + promptSwap
	return panelSpec{
		title:  promptTitle,
		top:    []string{"", promptLead + string(before) + "_" + string(after), "", m.th.dim.Render(hint), m.th.dim.Render(promptEdits)},
		bottom: []string{m.keyLine(keyPair{"enter", "Run"}, keyPair{"↑↓", "History"}, keyPair{"esc", wordCancel})},
	}
}

// outputText is the lines of the output wrapped to the panel.
func (m Model) outputText() []string {
	if m.output.running {
		return []string{runningLine}
	}
	width := max(min(m.width-2*panelWideMargin-panelBorderWidth, detailsMaxWidth), detailsMinWidth)
	return wrapAll(m.output.lines, width)
}

func (m Model) outputPanel() panelSpec {
	text := m.outputText()
	rows := m.detailsRows(len(text))
	top := max(0, min(m.output.top, len(text)-rows))
	shown := append([]string{""}, text[top:top+rows]...)
	if rows < len(text) {
		shown = append(shown, m.th.dim.Render(scrollHint("lines", top+1, top+rows, len(text), top+rows < len(text))))
	}
	return panelSpec{title: promptLead + m.output.line, top: shown, bottom: []string{m.keyLine(keyPair{panelScrollKeys, scrollWord}, keyPair{"esc", wordClose})}}
}

func (m Model) closeOutput() Model {
	m.output.cancel()
	m.output = nil
	return m
}

// outputKey handles a key while the output panel has the screen.
func (m Model) outputKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case keyCtrlC:
		m = m.closeOutput()
		m.quitting = true
		return m, tea.Quit
	case keyEsc, keyDetails, keyQuit:
		return m.closeOutput(), nil
	}
	total := len(m.outputText())
	rows := m.detailsRows(total)
	if to, ok := scrollKey(k, m.output.top, total-rows, rows-1); ok {
		v := *m.output
		v.top = to
		m.output = &v
	}
	return m, nil
}

// outputWheel scrolls the output panel by the wheel.
func (m Model) outputWheel(msg tea.MouseMsg, at tea.Mouse) Model {
	if _, ok := msg.(tea.MouseWheelMsg); ok {
		total := len(m.outputText())
		v := *m.output
		v.top = scrollWheel(at.Button, v.top, total-m.detailsRows(total), 1)
		m.output = &v
	}
	return m
}
