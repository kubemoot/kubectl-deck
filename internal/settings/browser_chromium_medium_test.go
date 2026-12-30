//go:build medium

package settings

import (
	"context"
	"os"
	"sync"
	"testing"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

// chrome drives a headless Chrome over the DevTools protocol.
type chrome struct{ ctx context.Context }

func newChrome(parent context.Context, t *testing.T) chrome {
	t.Helper()
	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.Flag("headless", true), chromedp.Flag("disable-gpu", true))
	if exe := os.Getenv("DECK_CHROME"); exe != "" {
		opts = append(opts, chromedp.ExecPath(exe)) // a confined snap Chromium cannot read the launcher file
	}
	if os.Getenv("CI") != "" {
		opts = append(opts, chromedp.NoSandbox)
	}
	alloc, cancelAlloc := chromedp.NewExecAllocator(parent, opts...)
	t.Cleanup(cancelAlloc)
	ctx, cancel := chromedp.NewContext(alloc)
	t.Cleanup(cancel)
	if err := chromedp.Run(ctx); err != nil {
		noBrowser(t, "Chrome", err)
	}
	return chrome{ctx: ctx}
}

func (c chrome) run(actions ...chromedp.Action) error { return chromedp.Run(c.ctx, actions...) }

func (c chrome) navigate(address string) error { return c.run(chromedp.Navigate(address)) }

func (c chrome) waitVisible(selector string) error {
	return c.run(chromedp.WaitVisible(selector, chromedp.ByQuery))
}

func (c chrome) location() (string, error) {
	var at string
	err := c.run(chromedp.Location(&at))
	return at, err
}

func (c chrome) evaluate(js string, res any) error {
	return c.run(chromedp.Evaluate(js, res, func(p *runtime.EvaluateParams) *runtime.EvaluateParams {
		return p.WithAwaitPromise(true)
	}))
}

func (c chrome) poll(js string) error {
	return c.run(chromedp.Poll(js, nil, chromedp.WithPollingTimeout(pollLimit)))
}

func (c chrome) press(keys string) error { return c.run(chromedp.KeyEvent(keys)) }

func (c chrome) traverse(back bool) error {
	if back {
		return c.run(chromedp.KeyEvent("\t", chromedp.KeyModifiers(1<<3))) // shift
	}
	return c.press("\t")
}

func (c chrome) focus(selector string) error {
	return c.run(chromedp.Focus(selector, chromedp.ByQuery))
}

func (c chrome) colorScheme(scheme string) error {
	return c.run(emulation.SetEmulatedMedia().WithFeatures([]*emulation.MediaFeature{{Name: "prefers-color-scheme", Value: scheme}}))
}

func (c chrome) watchDialogs() (func() []string, error) {
	var mu sync.Mutex
	var seen []string
	chromedp.ListenTarget(c.ctx, func(ev any) {
		d, ok := ev.(*page.EventJavascriptDialogOpening)
		if !ok {
			return
		}
		mu.Lock()
		seen = append(seen, d.Message)
		mu.Unlock()
		// The answer is sent apart: the listener must return before the browser can take another command.
		go func() { _ = c.run(page.HandleJavaScriptDialog(false)) }()
	})
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), seen...)
	}, nil
}
