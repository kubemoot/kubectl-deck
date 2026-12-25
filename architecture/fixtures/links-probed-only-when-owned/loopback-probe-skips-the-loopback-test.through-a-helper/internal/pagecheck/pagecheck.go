package pagecheck

import (
	"context"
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

func allowed(a string) bool { return loopbackHTTP(a) }

func (c Checker) Status(ctx context.Context, a string) int {
	if !allowed(a) {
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
