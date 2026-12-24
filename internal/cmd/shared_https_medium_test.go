//go:build medium

package cmd

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/menu"
	"github.com/kubemoot/kubectl-deck/internal/shared"
)

const (
	teamPath  = "/team.json"
	teamName  = "Team Grafana"
	teamFile  = `{"overrides":[{"name":"Grafana","rename":"` + teamName + `"},{"name":"Proxmox","hide":true}]}`
	noteCache = "using the copy of the last good fetch"
)

// tlsServer is an https server with the test's own certificate; refused handshakes are expected and not logged.

// notRead is how a shared file that was refused is reported.
const notRead = "was not read"

func tlsServer(t *testing.T, handle http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(handle)
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

func serving(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) }
}

// trusting is a transport whose root pool holds only the server's certificate.
func trusting(srv *httptest.Server) http.RoundTripper {
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	return &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
}

// httpsRun is deck with a settings file that names the address, a cache folder that lasts over runs, and the transport
// given to deck's own shared-file reader; nil leaves the default one, which does not trust the test's certificate.
type httpsRun struct {
	address, cache string
	transport      http.RoundTripper
}

// deck makes a new deck, as a new process would be, with the settings, the cache folder and the transport of the run.
func (r httpsRun) deck(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t, sample()...)
	settings, err := json.Marshal(map[string][]string{"shared": {r.address}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(h.cfg, settings, 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.settingsFlag = h.cfg
	base := h.app.getenv
	h.app.getenv = func(k string) string {
		if k == "XDG_CACHE_HOME" {
			return r.cache
		}
		return base(k)
	}
	loader := h.app.sharedLoader()
	loader.Transport = r.transport
	if _, ok := loader.Cache.(config.SharedCache); !ok {
		t.Fatalf("deck's loader has no file cache: %T", loader.Cache)
	}
	return h
}

// run runs the command and returns what it printed and warned.
func (r httpsRun) run(t *testing.T, args ...string) (out, warned string) {
	t.Helper()
	h := r.deck(t)
	if err := h.run(t, args...); err != nil {
		t.Fatalf("%v: %s", err, h.errOut.String())
	}
	return h.out.String(), h.errOut.String()
}

// validate runs settings validate, which fails on a shared file with refused fields, and returns everything it said.
func (r httpsRun) validate(t *testing.T) string {
	t.Helper()
	h := r.deck(t)
	if err := h.run(t, "settings", "validate", "--settings", h.cfg); err == nil {
		t.Error("settings validate passes a shared file with refused fields")
	}
	return h.errOut.String()
}

// names are the names of the listed rows; a hidden entry is not listed.
func (r httpsRun) names(t *testing.T) (listed []string, warned string) {
	t.Helper()
	out, warned := r.run(t, "list", "-o", "json")
	var rows []menu.Row
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, row := range rows {
		listed = append(listed, row.Name)
	}
	return listed, warned
}

func newHTTPSRun(t *testing.T, srv *httptest.Server) httpsRun {
	t.Helper()
	return httpsRun{address: srv.URL + teamPath, cache: filepath.Join(t.TempDir(), "cache"), transport: trusting(srv)}
}

// applied says the shared file's rename and hidden entry are in effect.
func applied(t *testing.T, listed []string) {
	t.Helper()
	all := strings.Join(listed, "\n")
	if !strings.Contains(all, teamName) || strings.Contains(all, "Proxmox") {
		t.Errorf("listed %q", listed)
	}
}

// notApplied says nothing of the shared file is in effect.
func notApplied(t *testing.T, listed []string) {
	t.Helper()
	all := strings.Join(listed, "\n")
	if strings.Contains(all, teamName) || !strings.Contains(all, "Grafana") || !strings.Contains(all, "Proxmox") {
		t.Errorf("listed %q", listed)
	}
}

// warns says the warnings hold the words; a note is wrapped to the screen, so lines are joined first.
func warns(t *testing.T, warned string, words ...string) {
	t.Helper()
	joined := strings.Join(strings.Fields(warned), " ")
	for _, w := range words {
		if !strings.Contains(joined, w) {
			t.Errorf("no %q in:\n%s", w, warned)
		}
	}
}

func TestMediumSharedFileOverHTTPSAppliesAndIsCached(t *testing.T) {
	srv := tlsServer(t, serving(teamFile))
	r := newHTTPSRun(t, srv)

	listed, warned := r.names(t)
	applied(t, listed)
	if strings.Contains(warned, noteCache) {
		t.Errorf("the file was fetched: %s", warned)
	}

	srv.Close()
	listed, warned = r.names(t)
	applied(t, listed)
	warns(t, warned, "could not be fetched", noteCache)
}

func TestMediumSharedFileOverOneMiBIsRefused(t *testing.T) {
	big := teamFile + strings.Repeat(" ", shared.MaxBytes)
	r := newHTTPSRun(t, tlsServer(t, serving(big)))
	listed, warned := r.names(t)
	notApplied(t, listed)
	warns(t, warned, notRead, "larger than")
}

func TestMediumSharedFileRedirectToHTTPIsRefused(t *testing.T) {
	var asked atomic.Int32
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		_, _ = io.WriteString(w, teamFile)
	}))
	t.Cleanup(plain.Close)
	r := newHTTPSRun(t, tlsServer(t, func(w http.ResponseWriter, req *http.Request) {
		http.Redirect(w, req, plain.URL+teamPath, http.StatusFound)
	}))
	listed, warned := r.names(t)
	notApplied(t, listed)
	warns(t, warned, notRead, "must be https")
	if n := asked.Load(); n != 0 {
		t.Errorf("the http address was asked %d times", n)
	}
}

func TestMediumSharedFileFromAnUntrustedCertificateIsRefused(t *testing.T) {
	var asked atomic.Int32
	r := newHTTPSRun(t, tlsServer(t, func(http.ResponseWriter, *http.Request) { asked.Add(1) }))
	r.transport = nil
	listed, warned := r.names(t)
	notApplied(t, listed)
	warns(t, warned, notRead, "tls: failed to verify certificate", "x509")
	if n := asked.Load(); n != 0 {
		t.Errorf("a request reached the server %d times", n)
	}
}

func TestMediumSharedFileFieldsItMayNotSetAreReportedAsIgnored(t *testing.T) {
	const body = `{"overrides":[{"name":"Grafana","rename":"` + teamName + `","url":"https://example.org/","command":["rm"]}]}`
	r := newHTTPSRun(t, tlsServer(t, serving(body)))
	out, warned := r.run(t, "list", "-o", "json")
	warns(t, warned, `is not allowed in a shared file and is ignored`, "run kubectl deck settings validate")
	if !strings.Contains(out, teamName) || strings.Contains(out, "example.org") {
		t.Errorf("%s", out)
	}
	warns(t, r.validate(t), `"url" is not allowed in a shared file and is ignored`, `"command" is not allowed in a shared file and is ignored`)
}
