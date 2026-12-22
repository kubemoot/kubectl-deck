package resource

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/portcheck"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

const (
	protoHTTP  = "http"
	protoHTTPS = "https"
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

// transportWords say how bytes travel and nothing about what is spoken: a port declared with one of them only has no
// protocol to report. A port name may start with one (tcp-postgresql), and the word after it names the protocol.
var transportWords = map[string]bool{"tcp": true, "udp": true, "tls": true, "http": true, "https": true}

// carriesProtocol are the transport prefixes after which a port name carries the protocol (tcp-postgresql); http-web
// does not carry one.
var carriesProtocol = map[string]bool{"tcp": true, "udp": true, "tls": true}

// plainNames are the port names that say what the port is for, not what it speaks.
var plainNames = map[string]bool{
	"web": true, "ui": true, "metrics": true, "admin": true, "api": true, "default": true, "main": true, "server": true,
	"service": true, "port": true,
}

// protocolWords are the first parts of a port name that name a protocol. A name that starts with any other word
// (tempo-zipkin, peer-service) names a use or a product, not a protocol, and deck claims nothing from it.
var protocolWords = map[string]bool{
	"http2": true, "h2": true, "h2c": true, "grpc": true, "mongo": true, "mongodb": true, "mysql": true, "redis": true,
	"postgres": true, "postgresql": true, "pgsql": true, "amqp": true, "amqps": true, "kafka": true, "nats": true,
	"mqtt": true, "mqtts": true, "ws": true, "wss": true, "ssh": true, "smtp": true, "imap": true, "pop3": true, "ftp": true,
	"ldap": true, "ldaps": true, "memcached": true, "zookeeper": true, "rtsp": true, "sip": true, "dns": true, "syslog": true,
}

// k8sPrefix starts the appProtocol values Kubernetes defines, such as kubernetes.io/h2c.
const k8sPrefix = "kubernetes.io/"

// nameWord is the word of the port name that may name a protocol: the first, or the one after tcp-, udp- or tls-. It is
// "" when the name says only how bytes travel (http, https, http-web, tcp) or what the port is for (web, metrics).
func nameWord(name string) string {
	first, rest, _ := strings.Cut(strings.ToLower(name), "-")
	if transportWords[first] {
		if !carriesProtocol[first] {
			return ""
		}
		first, _, _ = strings.Cut(rest, "-")
	}
	if plainNames[first] {
		return ""
	}
	return first
}

// Declared is the protocol the port says it speaks: its appProtocol unless that is only a transport (tcp, udp, tls, http,
// https), else the protocol its name starts with when that is a known protocol word (tcp-postgresql is postgresql). It is
// "" when the port says nothing more.
func (p Port) Declared() string {
	if app := strings.ToLower(p.AppProtocol); app != "" && !transportWords[app] {
		return strings.TrimPrefix(app, k8sPrefix)
	}
	if word := nameWord(p.Name); protocolWords[word] {
		return word
	}
	return ""
}

// Said is what the port says about itself for the check of the port: its declared protocol, else, for a name that is
// neither a protocol nor a plain one (tempo-zipkin), the name alone, marked so that no protocol is claimed from it.
func (p Port) Said() string {
	if d := p.Declared(); d != "" {
		return d
	}
	if nameWord(p.Name) != "" {
		return portcheck.Named(p.Name)
	}
	return ""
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
		return Port{}, fmt.Errorf("%s declares no port; pass --port with the port number to forward to (a container need not declare the ports it listens on)", what)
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
	return Port{}, ManyPortsError{What: what, Ports: ports}
}

// ManyPortsError says the object has several ports, none is named like a web page, and none was asked for. Build turns
// it into a plan that looks at each port.
type ManyPortsError struct {
	What  string
	Ports []Port
}

func (e ManyPortsError) Error() string {
	return fmt.Sprintf("%s has several ports and none is named like a web page (%s); pass --port: %s",
		e.What, strings.Join(webPortNames, ", "), listPorts(e.Ports))
}

// ListPorts writes ports for a message: number and name of each.
func ListPorts(ports []Port) string { return listPorts(ports) }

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
