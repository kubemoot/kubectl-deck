package loopback

import (
	"net"
	"slices"
	"strconv"
	"strings"
)

func HostOnPort(hostport string, port int) (string, bool) {
	host, got, err := net.SplitHostPort(hostport)
	if err != nil || got != strconv.Itoa(port) || strings.HasPrefix(hostport, "[") != strings.Contains(host, ":") {
		return "", false
	}
	return strings.ToLower(host), true
}

func HostIn(hostport string, port int, hosts ...string) bool {
	host, ok := HostOnPort(hostport, port)
	return ok && slices.Contains(hosts, host)
}

func OwnHost(hostport string, port int, label string) bool {
	hosts := []string{Name}
	if label != "" {
		hosts = append(hosts, strings.ToLower(label)+"."+Name)
	}
	return HostIn(hostport, port, hosts...)
}
