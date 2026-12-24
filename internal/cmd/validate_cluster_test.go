package cmd

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/discovery"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

func TestValidateDoesNotWaitForOrFailBecauseOfAClusterItCannotRead(t *testing.T) {
	const file = `{"overrides":[{"name":"Nowhere","group":"x"}]}`
	cases := map[string]func(*harness){
		"a discovery that never answers": func(h *harness) {
			h.app.newSession = h.sessionWith(h.app.newSession, func(s *session.Session) {
				s.Discover = func(ctx context.Context, _ discovery.Request) discovery.Result {
					<-ctx.Done()
					return discovery.Result{Entries: sample(), Incomplete: true}
				}
			})
		},
		"a connection that never answers": func(h *harness) {
			h.app.newSession = func(ctx context.Context, _ io.Writer) (*session.Session, error) {
				<-ctx.Done()
				return nil, ctx.Err()
			}
		},
		"a namespace only": func(h *harness) {
			h.app.newSession = h.sessionWith(h.app.newSession, func(s *session.Session) { s.Namespaces = []string{"mon"} })
		},
	}
	for name, arrange := range cases {
		h := newHarness(t, sample()...)
		if err := os.WriteFile(h.cfg, []byte(file), 0o600); err != nil {
			t.Fatal(err)
		}
		arrange(h)
		h.app.checkWait = 50 * time.Millisecond
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		err := h.runCtx(ctx, t, "settings", "validate")
		said := h.errOut.String()
		if err != nil || ctx.Err() != nil || !strings.Contains(said, notChecked) || strings.Contains(said, "matches no entry") {
			t.Errorf("%s: %v %q", name, err, said)
		}
		if !strings.Contains(h.out.String(), "is valid") {
			t.Errorf("%s: %q", name, h.out)
		}
	}
}
