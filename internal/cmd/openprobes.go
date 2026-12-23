package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/podstate"
	"github.com/kubemoot/kubectl-deck/internal/resource"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

// readinessTimeout is the safety net on the one read that explains a failed open.
const readinessTimeout = 10 * time.Second

// explainNotReady prints one line saying why no pod is ready, when the open of a forward failed because it waited for a
// ready pod and none came: the cluster's own record, such as "0 of 3 pods ready: Readiness probe failed: HTTP probe failed
// with statuscode: 503 (event 2m ago)". It says nothing for any other failure, when a pod is ready, when the entry is not a
// forward, or when the cluster cannot be read: the open's own error stands alone then.
func explainNotReady(ctx context.Context, w io.Writer, s *session.Session, e entry.Entry, openErr error) {
	var waited session.NoReadyPodError
	if e.Kind == entry.KindForward && errors.As(openErr, &waited) {
		sayNotReady(ctx, w, s, sourceOf(e))
	}
}

// explainNotReadyObject does the same when the argument named an object (deploy/api, pod/api-1) that has no ready pod, so
// no entry was built.
func explainNotReadyObject(ctx context.Context, w io.Writer, s *session.Session, err error) {
	var notReady resource.NotReadyError
	if errors.As(err, &notReady) {
		sayNotReady(ctx, w, s, podstate.Source{Namespace: notReady.Namespace, Target: notReady.Ref.String()})
	}
}

func sayNotReady(ctx context.Context, w io.Writer, s *session.Session, src podstate.Source) {
	ctx, cancel := context.WithTimeout(ctx, readinessTimeout)
	defer cancel()
	st, err := podstate.Read(ctx, s.Current().Client, src, time.Now())
	if err != nil || st.PodsReady > 0 {
		return
	}
	_, _ = fmt.Fprintln(w, st.Summary())
}

// sourceOf is the pods an entry's forward goes to.
func sourceOf(e entry.Entry) podstate.Source {
	return podstate.Source{Namespace: e.Namespace, Target: e.Target, Of: e.Of, Remote: e.RemotePort}
}
