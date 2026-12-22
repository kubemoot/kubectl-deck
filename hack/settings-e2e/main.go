// Command settings-e2e drives the settings page of a running "kubectl deck settings" the way a browser would, for
// scripts/e2e-kind.sh: it redeems the one-time address the stand-in browser was given, checks that the page refuses what
// it must, saves an entry, shows that a command is written only after the terminal answers, and quits the page.
//
// Usage: settings-e2e <file holding the address> <settings file> <deck's input pipe>
package main

import (
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const deadline = 60 * time.Second

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: settings-e2e <address file> <settings file> <input pipe>")
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Args[2], os.Args[3]); err != nil {
		fmt.Fprintln(os.Stderr, "FAIL:", err)
		os.Exit(1)
	}
	fmt.Println("settings page ok")
}

type page struct {
	client *http.Client
	base   string
	// origin is the address without the random path prefix: what a browser sends as the Origin header.
	origin string
	cookie *http.Cookie
	csrf   string
}

func run(addressFile, configFile, pipe string) error {
	opened, err := waitForAddress(addressFile)
	if err != nil {
		return err
	}
	address, launcher, err := launcherAddress(opened)
	if err != nil {
		return err
	}
	p, err := signIn(address)
	if err != nil {
		return err
	}
	if err := until("the launcher page to be removed after the redeem", func() bool { _, err := os.Stat(launcher); return os.IsNotExist(err) }); err != nil {
		return err
	}
	if err := p.refusals(address); err != nil {
		return err
	}
	if err := p.saveEntry(configFile); err != nil {
		return err
	}
	if err := p.commandNeedsTheTerminal(configFile, pipe); err != nil {
		return err
	}
	return nil
}

// until polls a state, with a deadline as the safety net.
func until(what string, ok func() bool) error {
	end := time.Now().Add(deadline)
	for !ok() {
		if time.Now().After(end) {
			return fmt.Errorf("timed out waiting for %s", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
	return nil
}

func waitForAddress(file string) (string, error) {
	var address string
	err := until("the browser to be given an address", func() bool {
		data, err := os.ReadFile(file)
		address = strings.TrimSpace(string(data))
		return err == nil && address != ""
	})
	return address, err
}

// launcherAddress reads the one-time address out of the launcher page the browser was given. The browser's own argument
// must be a file address: the address with the one-time code is never on a command line.
func launcherAddress(opened string) (address, path string, err error) {
	u, perr := url.Parse(opened)
	if perr != nil || u.Scheme != "file" {
		return "", "", fmt.Errorf("the browser was given %q, which is not a file address", opened)
	}
	if strings.Contains(opened, "/s/") {
		return "", "", fmt.Errorf("the one-time address is on the opener's command line: %q", opened)
	}
	data, err := os.ReadFile(u.Path)
	if err != nil {
		return "", "", err
	}
	const marker = `<a href="`
	i := strings.Index(string(data), marker)
	if i < 0 {
		return "", "", fmt.Errorf("the launcher page holds no address")
	}
	rest := string(data)[i+len(marker):]
	return html.UnescapeString(rest[:strings.Index(rest, `"`)]), u.Path, nil
}

func newClient() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func signIn(address string) (*page, error) {
	i := strings.Index(address, "/s/")
	if i < 0 || !strings.HasPrefix(address, "http://127.0.0.1:") {
		return nil, fmt.Errorf("the address %q is not a 127.0.0.1 settings address", address)
	}
	p := &page{client: newClient(), base: address[:i]}
	if u, err := url.Parse(address); err == nil {
		p.origin = u.Scheme + "://" + u.Host
	}
	resp, err := p.client.Get(address)
	if err != nil {
		return nil, err
	}
	redeemed, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(resp.Cookies()) != 1 || !strings.Contains(string(redeemed), `http-equiv="refresh" content="0;url=`+p.base[strings.Index(p.base[len("http://"):], "/")+len("http://"):]+`/"`) {
		return nil, fmt.Errorf("redeeming the address gave %d, not the page that sets the cookie and refreshes to /", resp.StatusCode)
	}
	p.cookie = resp.Cookies()[0]
	body, _, err := p.get(p.cookie, "")
	if err != nil {
		return nil, err
	}
	const marker = `data-csrf="`
	j := strings.Index(body, marker)
	if j < 0 {
		return nil, fmt.Errorf("the page has no CSRF token")
	}
	rest := body[j+len(marker):]
	p.csrf = rest[:strings.Index(rest, `"`)]
	return p, nil
}

func (p *page) get(c *http.Cookie, host string) (string, int, error) {
	req, err := http.NewRequest(http.MethodGet, p.base+"/", nil)
	if err != nil {
		return "", 0, err
	}
	if host != "" {
		req.Host = host
	}
	if c != nil {
		req.AddCookie(c)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	return string(data), resp.StatusCode, nil
}

func (p *page) post(path string, form url.Values, origin string, withCSRF bool) (int, error) {
	if withCSRF {
		form.Set("csrf", p.csrf)
	}
	req, err := http.NewRequest(http.MethodPost, p.base+path, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	req.AddCookie(p.cookie)
	resp, err := p.client.Do(req)
	if err != nil {
		return 0, err
	}
	_ = resp.Body.Close()
	return resp.StatusCode, nil
}

// refusals checks what the page must turn away: a used address, no cookie, another Host, another Origin, no CSRF token.
func (p *page) refusals(address string) error {
	again, err := newClient().Get(address)
	if err != nil {
		return err
	}
	_ = again.Body.Close()
	if again.StatusCode != http.StatusForbidden {
		return fmt.Errorf("the one-time address worked twice: %d", again.StatusCode)
	}
	checks := []struct {
		what string
		code func() (int, error)
	}{
		{"a request with no cookie", func() (int, error) { return p.getCode(nil, "") }},
		{"a request with another Host", func() (int, error) { return p.getCode(p.cookie, "evil.example") }},
		{"a post with another Origin", func() (int, error) {
			return p.post("/settings", url.Values{"bannerMode": {"off"}}, "http://evil.example", true)
		}},
		{"a post with no CSRF token", func() (int, error) { return p.post("/settings", url.Values{"bannerMode": {"off"}}, p.origin, false) }},
	}
	for _, c := range checks {
		if code, err := c.code(); err != nil || code != http.StatusForbidden {
			return fmt.Errorf("%s got %d %v, want 403", c.what, code, err)
		}
	}
	return nil
}

func (p *page) getCode(c *http.Cookie, host string) (int, error) {
	_, code, err := p.get(c, host)
	return code, err
}

func readFile(path string) string {
	data, _ := os.ReadFile(path)
	return string(data)
}

func (p *page) saveEntry(configFile string) error {
	form := url.Values{"was": {""}, "name": {"E2E link"}, "kind": {"url"}, "url": {"https://example.org"}, "key": {"z"}}
	if code, err := p.post("/entries/save", form, p.origin, true); err != nil || code != http.StatusOK {
		return fmt.Errorf("saving an entry got %d %v", code, err)
	}
	if !strings.Contains(readFile(configFile), "E2E link") {
		return fmt.Errorf("the entry was not written")
	}
	return nil
}

// commandNeedsTheTerminal posts a command, checks it is not written, answers y in the terminal's input, and checks it is.
func (p *page) commandNeedsTheTerminal(configFile, pipe string) error {
	form := url.Values{"was": {""}, "name": {"E2E run"}, "kind": {"command"}, "command": {"echo\ne2e-command"}}
	if code, err := p.post("/entries/save", form, p.origin, true); err != nil || code != http.StatusOK {
		return fmt.Errorf("posting a command got %d %v", code, err)
	}
	if body, _, _ := p.get(p.cookie, ""); !strings.Contains(body, "Waiting for the terminal") {
		return fmt.Errorf("the page does not say the command waits for the terminal")
	}
	if strings.Contains(readFile(configFile), "e2e-command") {
		return fmt.Errorf("a command was written by a post alone")
	}
	in, err := os.OpenFile(pipe, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	if _, err := in.WriteString("y\n"); err != nil {
		return err
	}
	return until("the allowed command to be saved", func() bool { return strings.Contains(readFile(configFile), "e2e-command") })
}
