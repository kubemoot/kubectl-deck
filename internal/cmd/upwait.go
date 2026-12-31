package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/resource"
	"github.com/kubemoot/kubectl-deck/internal/safego"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

const (
	healthPathFlag  = "health-path"
	waitTimeoutFlag = "wait-timeout"
	// waitTimeout is the safety net of the wait for an app; the normal path ends when it answers.
	waitTimeout = 2 * time.Minute
	// The pause after an answer that is not ready, doubled up to the most.
	firstRetry = 50 * time.Millisecond
	mostRetry  = 2 * time.Second
	noAnswer   = "no answer"
)

// appWait is how up waits for the app behind each forward.
type appWait struct {
	// path is asked in place of the path of the entry; empty keeps that one.
	path string
	// timeout is the safety net; 0 does not wait.
	timeout time.Duration
	// check asks the address once.
	check func(ctx context.Context, address string) (int, error)
}

// checkWaitFlags refuses a health path that is not a path, and a negative timeout.
func checkWaitFlags(path string, timeout time.Duration) error {
	if timeout < 0 {
		return usageError{"--" + waitTimeoutFlag + " cannot be negative"}
	}
	if path == "" {
		return nil
	}
	u, err := url.Parse(path)
	if err != nil || u.IsAbs() || u.Host != "" || !strings.HasPrefix(path, "/") || sanitize.Line(path) != path {
		return usageError{"--" + healthPathFlag + " must be a path that starts with one /"}
	}
	return nil
}

// target is the address asked for a forward that answers on address.
func (w appWait) target(address string) string {
	u, err := url.Parse(address)
	if err != nil || w.path == "" {
		return address
	}
	h, err := url.Parse(w.path)
	if err != nil {
		return address
	}
	u.Path, u.RawPath, u.RawQuery = h.Path, h.RawPath, h.RawQuery
	return u.String()
}

// awaited says whether the line is of a forward that is up, whose app is waited for. A forward that starts on its first
// use has none yet.
func awaited(l upLine) bool { return l.State == upUp || l.State == upReused }

// waitsFor says whether the forward is known to lead to an app that speaks HTTP: a health path is asked for, the entry
// opens a page (it has a path or an address), it comes from the catalog, or its port says so. Any other forward, a
// database or a raw TCP port, is ready when it is up.
func (w appWait) waitsFor(ctx context.Context, s *session.Session, e entry.Entry) bool {
	if w.path != "" || e.Path != "" || e.URL != "" || e.Source == entry.SourceCatalog {
		return true
	}
	c, err := s.Identified(ctx)
	return err == nil && resource.DeclaresHTTP(ctx, c.Pin.Client, e.Namespace, e.Target, e.RemotePort)
}

// awaitApps waits until the app behind each forward that is up answers, all at once, and turns the line of one that did
// not in time into a failed one. A forward that no line that is up shares is then stopped.
func awaitApps(ctx context.Context, errOut io.Writer, s *session.Session, entries []entry.Entry, lines []upLine, w appWait) {
	if w.timeout == 0 {
		return
	}
	limited, cancel := context.WithTimeout(ctx, w.timeout)
	defer cancel()
	said := &lockedWriter{w: errOut}
	failed := make([]string, len(lines))
	var wg sync.WaitGroup
	for i, l := range lines {
		if !awaited(l) {
			continue
		}
		wg.Add(1)
		safego.Go(func() {
			defer wg.Done()
			if w.waitsFor(limited, s, entries[i]) {
				failed[i] = w.await(limited, said, l)
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return // the run was told to end
	}
	for i, why := range failed {
		if why != "" {
			lines[i].State, lines[i].Address, lines[i].Error = upFailed, "", why
		}
	}
	stopUnanswered(s, entries, lines, failed)
}

// stopUnanswered stops the forwards whose every entry failed to answer.
func stopUnanswered(s *session.Session, entries []entry.Entry, lines []upLine, failed []string) {
	for _, group := range groupsByForward(entries) {
		answered := slices.ContainsFunc(group, func(i int) bool { return lines[i].State != upFailed })
		if !answered && failed[group[0]] != "" {
			s.StopForward(entries[group[0]])
		}
	}
}

// await asks until the app answers with a status below 500, or ctx ends. It returns "" when it answered, else what was
// last seen.
func (w appWait) await(ctx context.Context, errOut io.Writer, l upLine) string {
	seen, pause, told := noAnswer, firstRetry, false
	address := w.target(l.Address)
	for {
		code, err := w.check(ctx, address)
		if err == nil && code > 0 && code < http.StatusInternalServerError {
			return ""
		}
		if ctx.Err() == nil {
			seen = describeAnswer(code, err)
			if !told {
				told = true
				_, _ = fmt.Fprintf(errOut, "%s: waiting for the app to answer: %s\n", sanitize.Line(l.Name), seen)
			}
		}
		select {
		case <-ctx.Done():
			return seen + " after " + shortDuration(w.timeout)
		case <-time.After(pause):
		}
		pause = min(pause*2, mostRetry)
	}
}

// describeAnswer says what one look saw.
func describeAnswer(code int, err error) string {
	var ne net.Error
	switch {
	case err == nil && code > 0:
		return "HTTP " + strconv.Itoa(code)
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection refused"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, syscall.ECONNRESET):
		return "connection closed without an answer"
	case err == nil, errors.As(err, &ne) && ne.Timeout():
		return noAnswer
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return sanitize.Line(err.Error())
}

// shortDuration is a duration without the zero parts at its end: 2m, not 2m0s.
func shortDuration(d time.Duration) string {
	out := d.String()
	if strings.HasSuffix(out, "m0s") {
		out = strings.TrimSuffix(out, "0s")
	}
	if strings.HasSuffix(out, "h0m") {
		out = strings.TrimSuffix(out, "0m")
	}
	return out
}

// lockedWriter lets the waits that run at once write whole lines.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}
