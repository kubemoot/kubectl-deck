package resource

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/kube"
	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// The names and appProtocols, and the numbers, that mark a Service port as one that may serve a web page.
var (
	httpPortWords   = []string{"http", "https", "web", "ui", "http2", "h2c", "kubernetes.io/h2c"}
	httpPortNumbers = []int32{80, 443, 8080, 8443, 3000, 9090}
)

// looksHTTP says whether a Service port looks like HTTP by its name, appProtocol or number.
func looksHTTP(p corev1.ServicePort) bool {
	if p.Protocol != "" && p.Protocol != protocolTCP {
		return false
	}
	return saysHTTP(p.Name, deref(p.AppProtocol)) || slices.Contains(httpPortNumbers, p.Port)
}

// saysHTTP says whether a port's name or appProtocol says it speaks HTTP.
func saysHTTP(name, appProtocol string) bool {
	return slices.Contains(httpPortWords, strings.ToLower(name)) ||
		slices.Contains(httpPortWords, strings.ToLower(appProtocol))
}

// DeclaresHTTP says whether the port a forward goes to says it speaks HTTP: by the name the forward gives it, else by
// the name or appProtocol the target declares for it. A number alone says nothing, and neither does a target that
// cannot be read.
func DeclaresHTTP(ctx context.Context, client kube.Client, namespace, target string, port entry.PortRef) bool {
	if saysHTTP(string(port), "") {
		return true
	}
	ref, err := entry.ParseRef(target)
	if err != nil || port == "" {
		return false
	}
	src, err := read(ctx, client, Request{Ref: ref, Namespace: namespace})
	if err != nil {
		return false
	}
	found, err := askedPort(src.ports, string(port), ref.Name)
	return err == nil && saysHTTP(found.Name, found.AppProtocol)
}

// httpPort says whether a port of the Service looks like HTTP, and which port its row shows: the one open svc/<name>
// takes on its own when there is one, else the first that looks like HTTP. An ExternalName Service has nothing to
// forward to.
func httpPort(svc corev1.Service) (Port, bool) {
	i := slices.IndexFunc(svc.Spec.Ports, looksHTTP)
	if svc.Spec.Type == corev1.ServiceTypeExternalName || i < 0 {
		return Port{}, false
	}
	if chosen, err := ChoosePort(servicePorts(svc), "", svc.Name); err == nil {
		return chosen, true
	}
	p := svc.Spec.Ports[i]
	return Port{Name: p.Name, Number: p.Port}, true
}

// HTTPServices are the Services of the namespace with a port that looks like HTTP, as forward entries sorted by name,
// each on its first such port. They are not saved anywhere. identity is the cluster they belong to.
func HTTPServices(ctx context.Context, client kube.Client, namespace, identity string) ([]entry.Entry, error) {
	list, err := client.CoreV1().Services(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		asked := kubeerr.Refusal{Verb: kubeerr.VerbList, Resource: kubeerr.Services, Namespace: sanitize.Line(namespace)}
		if words, ok := kubeerr.Refused(err, asked, "list the HTTP Services of the namespace"); ok {
			return nil, errors.New(sanitize.Line(words))
		}
		kind, words := kubeerr.Explain(err)
		msg := fmt.Sprintf("cannot list services in namespace %s: %s", sanitize.Line(namespace), sanitize.Line(words))
		if advice := kubeerr.Advice(kind); advice != "" {
			msg += ". " + advice
		}
		return nil, errors.New(msg)
	}
	var out []entry.Entry
	for _, svc := range list.Items {
		port, ok := httpPort(svc)
		if !ok {
			continue
		}
		out = append(out, entry.Entry{
			Name: svc.Name, Kind: entry.KindForward, Namespace: namespace, Target: ServiceTarget(svc.Name),
			RemotePort: port.ref(), Path: DefaultPath, Cluster: identity,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
