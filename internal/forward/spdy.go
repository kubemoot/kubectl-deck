package forward

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/portforward"
	"k8s.io/client-go/transport/spdy"
	"k8s.io/streaming/pkg/httpstream"

	"github.com/kubemoot/kubectl-deck/internal/kube"
	"github.com/kubemoot/kubectl-deck/internal/loopback"
	"github.com/kubemoot/kubectl-deck/internal/safego"
)

// SPDY is the Backend that uses client-go's port-forward: SPDY tunneled over a WebSocket, with a
// fallback to plain SPDY when the API server or a proxy does not upgrade the WebSocket. It listens
// on the loopback address only.
type SPDY struct {
	Config *rest.Config
	Client kube.Client
}

var _ Backend = SPDY{}

// Forward runs until ctx is cancelled or the connection ends.
func (b SPDY) Forward(ctx context.Context, namespace, pod string, localPort, remotePort int, ready func(int)) error {
	req := b.Client.CoreV1().RESTClient().Post().Resource("pods").Namespace(namespace).Name(pod).SubResource("portforward")
	dialer, err := b.dialer(req.URL())
	if err != nil {
		return err
	}
	readyCh := make(chan struct{})
	ports := []string{fmt.Sprintf("%d:%d", localPort, remotePort)}
	fw, err := portforward.NewOnAddressesForStreamingWithContext(ctx, dialer, loopback.Hosts, ports, readyCh, io.Discard, io.Discard)
	if err != nil {
		return err
	}
	errCh := make(chan error, 1)
	safego.Go(func() { errCh <- fw.ForwardPorts() })
	select {
	case <-readyCh:
		got, perr := fw.GetPorts()
		if perr != nil || len(got) == 0 {
			return errors.New("the forward did not report its port")
		}
		ready(int(got[0].Local))
	case err := <-errCh:
		return bindFailure(err)
	}
	return bindFailure(<-errCh)
}

// listenFailure is the text client-go gives when it cannot listen on the requested port.
const listenFailure = "unable to listen on any of the requested ports"

// bindFailure turns client-go's listen failure into ErrPortInUse, so the run reports it instead of retrying.
func bindFailure(err error) error {
	if err != nil && strings.Contains(err.Error(), listenFailure) {
		return fmt.Errorf("%w: %s", ErrPortInUse, describe(err))
	}
	return err
}

func (b SPDY) dialer(u *url.URL) (httpstream.Dialer, error) {
	parsed, err := url.Parse(u.String())
	if err != nil {
		return nil, err
	}
	transport, upgrader, err := spdy.RoundTripperFor(b.Config)
	if err != nil {
		return nil, err
	}
	spdyDialer := spdy.NewDialerForStreaming(upgrader, &http.Client{Transport: transport}, http.MethodPost, parsed)
	tunnel, err := portforward.NewSPDYOverWebsocketDialerForStreaming(parsed, b.Config)
	if err != nil {
		return nil, err
	}
	return portforward.NewFallbackDialerForStreaming(tunnel, spdyDialer, func(err error) bool {
		return httpstream.IsUpgradeFailure(err) || httpstream.IsHTTPSProxyError(err)
	}), nil
}
