package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/kubemoot/kubectl-deck/internal/menu"
)

const clusterWords = "prod-eu-west (PCI)"

func headerView(t *testing.T, h Header, width, height int) (Model, string) {
	t.Helper()
	ctl := &fakeCtl{rows: rows(), changes: make(chan struct{}), hdr: &h}
	next, _ := New(context.Background(), ctl).Update(tea.WindowSizeMsg{Width: width, Height: height})
	m := next.(Model)
	return m, viewText(m)
}

func TestTheHeaderOfAProductionContextSaysSoAtAnySize(t *testing.T) {
	for name, size := range map[string][2]int{"full": {140, 40}, "compact": {60, 16}} {
		m, out := headerView(t, Header{Context: "p", Production: true, Label: clusterWords + "\x1b[2J"}, size[0], size[1])
		if !strings.Contains(out, strings.TrimSpace(productionWord)) || !strings.Contains(out, clusterWords) || strings.Contains(out, "\x1b[2J") {
			t.Errorf("%s:\n%s", name, out)
		}
		plain, _ := headerView(t, Header{Context: "p"}, size[0], size[1])
		if m.chromeRows() != plain.chromeRows()+1 {
			t.Errorf("%s: the banner takes one row: %d and %d", name, m.chromeRows(), plain.chromeRows())
		}
	}
}

func TestALabelAloneIsAHeaderFactNotABanner(t *testing.T) {
	_, out := headerView(t, Header{Context: "p", Label: clusterWords}, 140, 40)
	if strings.Contains(out, strings.TrimSpace(productionWord)) || !strings.Contains(out, clusterWords) {
		t.Errorf("%s", out)
	}
}

const fromSecret = "admin, password from monitoring/grafana"

func TestAProductionContextSaysOnTheLoginLineThatNoLoginIsSent(t *testing.T) {
	m, _ := headerView(t, Header{Context: "p", Production: true}, 140, 40)
	row := menu.Row{Login: fromSecret, LoginMode: menu.LoginClipboard}
	if login, sentBy := m.loginFields(row); login != fromSecret+"; "+loginNotSent || sentBy != "" {
		t.Errorf("%q, %q", login, sentBy)
	}
	plain, _ := headerView(t, Header{Context: "p"}, 140, 40)
	if login, sentBy := plain.loginFields(row); login != fromSecret || sentBy != loginModeWords(menu.LoginClipboard) {
		t.Errorf("%q, %q", login, sentBy)
	}
}

func TestAnEntryWithNoLoginModeKeepsItsLoginLine(t *testing.T) {
	m, _ := headerView(t, Header{Context: "p", Production: true}, 140, 40)
	if login, sentBy := m.loginFields(menu.Row{Login: "token: kubectl create token x"}); login != "token: kubectl create token x" || sentBy != "" {
		t.Errorf("%q, %q", login, sentBy)
	}
}

func TestTheClipboardOptOutSaysOnTheLoginLineThatNoLoginIsCopied(t *testing.T) {
	m, _ := headerView(t, Header{Context: "p", ClipboardOff: true}, 140, 40)
	copied := menu.Row{Login: fromSecret, LoginMode: menu.LoginClipboard}
	if login, sentBy := m.loginFields(copied); login != fromSecret+"; "+loginNotCopied || sentBy != "" {
		t.Errorf("%q, %q", login, sentBy)
	}
	header := menu.Row{Login: fromSecret, LoginMode: menu.LoginHeader}
	if login, sentBy := m.loginFields(header); login != fromSecret || sentBy != loginModeWords(menu.LoginHeader) {
		t.Errorf("a header login keeps working: %q, %q", login, sentBy)
	}
}
