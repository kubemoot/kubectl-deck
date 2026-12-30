package forward

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

// flaky is a listener that fails once in a passing way, gives one connection, and then is closed.
type flaky struct {
	net.Listener
	answers []error
}

func (f *flaky) Accept() (net.Conn, error) {
	err := f.answers[0]
	f.answers = f.answers[1:]
	if err != nil {
		return nil, err
	}
	return &net.TCPConn{}, nil
}

func TestAcceptingGoesOnAfterAPassingErrorAndEndsWithTheListener(t *testing.T) {
	ln := &flaky{answers: []error{errors.New("too many open files"), nil, net.ErrClosed}}
	got := 0
	acceptEach(context.Background(), ln, time.Microsecond, func(net.Conn) { got++ })
	if got != 1 || len(ln.answers) != 0 {
		t.Fatalf("%d connections, %d answers left", got, len(ln.answers))
	}
}

func TestAcceptingThatPausesEndsWhenTheContextDoes(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	acceptEach(ctx, &flaky{answers: []error{errors.New("too many open files")}}, time.Hour, func(net.Conn) {
		t.Error("a connection came from nowhere")
	})
}
