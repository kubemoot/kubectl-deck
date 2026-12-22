package resource

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

const (
	protoHTTP  = "http"
	protoHTTPS = "https"
	protoHTTP2 = "http2"
)

// webPortNames are the port names that usually serve a page, in the order deck prefers them.
var webPortNames = []string{protoHTTP, protoHTTPS, "web", "ui", "http-web"}

// Port is one port an object offers: its name (may be empty) and number.
type Port struct {
	Name   string
	Number int32
	// AppProtocol is the Service port's appProtocol, when it sets one.
	AppProtocol string
}

// declaredProtocols are the protocols a port may declare, by appProtocol or by the first word of its name (the
// convention of a name such as tcp-postgres or grpc-web).
var declaredProtocols = map[string]string{
	"grpc": "grpc", protoHTTP: protoHTTP, protoHTTP2: protoHTTP2, "h2c": protoHTTP2, "kubernetes.io/h2c": protoHTTP2, protoHTTPS: protoHTTPS,
	"tcp": "tcp", "tls": "tls", "mongo": "mongo", "mysql": "mysql", "redis": "redis", "postgres": "postgres",
}

// Declared is the protocol the port says it speaks: its appProtocol, else the first word of its name, else "".
func (p Port) Declared() string {
	if d, ok := declaredProtocols[strings.ToLower(p.AppProtocol)]; ok {
		return d
	}
	word, _, _ := strings.Cut(strings.ToLower(p.Name), "-")
	return declaredProtocols[word]
}

// ref is the port as an entry holds it: the name when there is one, so a named target port resolves per pod and the
// scheme follows the name, else the number.
func (p Port) ref() entry.PortRef {
	if p.Name != "" {
		return entry.PortRef(p.Name)
	}
	return entry.PortRef(strconv.Itoa(int(p.Number)))
}

func (p Port) String() string {
	if p.Name != "" {
		return fmt.Sprintf("%s (%d)", sanitize.Line(p.Name), p.Number)
	}
	return strconv.Itoa(int(p.Number))
}

// ChoosePort picks the port to forward to: the one asked for (a number or a name), else the only port, else the first
// web port by name, else it refuses and lists the ports. what names the object for the message.
func ChoosePort(ports []Port, asked, what string) (Port, error) {
	if asked != "" {
		return askedPort(ports, asked, what)
	}
	switch len(ports) {
	case 0:
		return Port{}, fmt.Errorf("%s declares no port; pass --port with the port to forward to", what)
	case 1:
		return ports[0], nil
	}
	for _, want := range webPortNames {
		for _, p := range ports {
			if strings.EqualFold(p.Name, want) {
				return p, nil
			}
		}
	}
	return Port{}, fmt.Errorf("%s has several ports and none is named like a web page (%s); pass --port: %s",
		what, strings.Join(webPortNames, ", "), listPorts(ports))
}

func askedPort(ports []Port, asked, what string) (Port, error) {
	n, err := strconv.Atoi(asked)
	isNumber := err == nil
	for _, p := range ports {
		if (isNumber && int(p.Number) == n) || (!isNumber && p.Name == asked) {
			return p, nil
		}
	}
	if len(ports) == 0 {
		return undeclaredPort(asked, n, isNumber, what)
	}
	return Port{}, fmt.Errorf("%s has no port %q; the ports are %s", what, asked, listPorts(ports))
}

// undeclaredPort handles --port for an object that declares no port: a pod need not declare the ports it serves, so a
// number is trusted, and a name cannot be resolved.
func undeclaredPort(asked string, n int, isNumber bool, what string) (Port, error) {
	const maxPort = 65535
	if isNumber && n > 0 && n <= maxPort {
		return Port{Number: int32(n)}, nil
	}
	return Port{}, fmt.Errorf("%s declares no port named %q; pass a port number", what, asked)
}

func listPorts(ports []Port) string {
	parts := make([]string, len(ports))
	for i, p := range ports {
		parts[i] = p.String()
	}
	return strings.Join(parts, ", ")
}
