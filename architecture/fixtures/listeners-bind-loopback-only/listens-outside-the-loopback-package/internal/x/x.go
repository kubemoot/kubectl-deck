package x

import "net"

func f() {
	net.Listen("tcp", "x")
}
