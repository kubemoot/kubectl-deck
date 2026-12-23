package pagecheck

import (
	"context"
	"net"
	"net/http"
)

type Checker struct{}

func Loopback(a string) bool { return true }

func loopbackHTTP(a string) bool { return true }

func send(ctx context.Context, a string) int {
	resp, err := http.DefaultClient.Do(nil)
	return 0
}

func Reach(ctx context.Context, a string) int {
	return send(ctx, a)
}

func (c Checker) Status(ctx context.Context, a string) int {
	if !loopbackHTTP(a) {
		return 0
	}
	return send(ctx, a)
}

func (c Checker) Note(ctx context.Context, a string) string {
	if c.Status(ctx, a) == 404 {
		return "not found"
	}
	return ""
}

func Ping(a string) error {
	c, err := net.Dial("tcp", a)
	if err != nil {
		return err
	}
	return c.Close()
}

type Cache struct{}

func (c *Cache) Get(k string) string { return k }

func Lookup(c *Cache, k string) string {
	return c.Get(k)
}
