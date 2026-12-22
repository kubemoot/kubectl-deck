package loopback

import "net"

var Hosts = []string{"localhost"}

var v4 = "127.0.0.1"

var v6 = "::1"

func Open() {
	net.Listen("tcp", "x")
}

var v8 = "10.0.0.1"
