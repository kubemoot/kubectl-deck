package shared

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/weburl"
)

// fetchTimeout is the safety net on a fetch; an answer ends it sooner.
const fetchTimeout = 5 * time.Second

// maxRedirects is how many https redirects a fetch follows.
const maxRedirects = 5

const (
	secureScheme = "https://"
	schemeMark   = "://"
	headerETag   = "ETag"
	headerMatch  = "If-None-Match"
)

// Cached is the last good answer of an address.
type Cached struct {
	ETag string
	Body []byte
}

// Cache keeps the last good answer of each address.
type Cache interface {
	Get(address string) (Cached, bool)
	Put(address string, c Cached) error
}

// Layer is what one source of the settings file's "shared" list gave.
type Layer struct {
	Source string
	File   File
	// Notes say what could not be read or was left out.
	Notes []string
}

// Loader reads the shared files. An address is fetched once in a run; a path is read each time.
type Loader struct {
	Cache Cache
	// Transport sends the requests; nil is the default one.
	Transport http.RoundTripper

	mu      sync.Mutex
	fetched map[string]Layer
}

// IsAddress says whether the source is written as an address, not as a path.
func IsAddress(source string) bool { return strings.Contains(source, schemeMark) }

// CheckAddress refuses an address that is not a plain https one.
func CheckAddress(address string) error {
	if _, err := weburl.Validate(address); err != nil {
		return err
	}
	if !strings.HasPrefix(strings.ToLower(address), secureScheme) {
		return errors.New("a shared file by address must be https")
	}
	return nil
}

// Load reads one source; base is the folder a relative path starts from.
func (l *Loader) Load(ctx context.Context, source, base string) Layer {
	if IsAddress(source) {
		return l.address(ctx, source)
	}
	path := source
	if !filepath.IsAbs(path) {
		path = filepath.Join(base, path)
	}
	data, err := readPath(path)
	if err != nil {
		return failed(source, err)
	}
	return layerOf(source, data)
}

func readPath(path string) ([]byte, error) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(io.LimitReader(f, MaxBytes+1))
}

func failed(source string, err error) Layer {
	return Layer{Source: source, Notes: []string{fmt.Sprintf("shared %s was not read: %v", source, err)}}
}

func layerOf(source string, data []byte) Layer {
	file, ignored, err := Parse(data)
	if err != nil {
		return failed(source, err)
	}
	out := Layer{Source: source, File: file}
	for _, i := range ignored {
		out.Notes = append(out.Notes, "shared "+source+": "+i)
	}
	return out
}

func (l *Loader) address(ctx context.Context, address string) Layer {
	l.mu.Lock()
	defer l.mu.Unlock()
	if got, ok := l.fetched[address]; ok {
		return got
	}
	got := l.fetchLayer(ctx, address)
	if l.fetched == nil {
		l.fetched = map[string]Layer{}
	}
	l.fetched[address] = got
	return got
}

// fetchLayer fetches the address, or uses the cached copy, with a note, when the fetch fails.
func (l *Loader) fetchLayer(ctx context.Context, address string) Layer {
	if err := CheckAddress(address); err != nil {
		return failed(address, err)
	}
	var had Cached
	cached := false
	if l.Cache != nil {
		had, cached = l.Cache.Get(address)
	}
	got, err := l.fetch(ctx, address, had, cached)
	switch {
	case err != nil && cached:
		return lastGood(address, had, "could not be fetched", err)
	case err != nil:
		return failed(address, err)
	}
	if _, _, perr := Parse(got.Body); perr != nil && cached {
		return lastGood(address, had, "answered something that is not a shared file", perr)
	}
	return l.keep(address, got, had)
}

// lastGood is the cached copy, with a note that says why it is used.
func lastGood(address string, had Cached, what string, cause error) Layer {
	out := layerOf(address, had.Body)
	out.Notes = append(out.Notes, fmt.Sprintf("shared %s %s (%v); using the copy of the last good fetch", address, what, cause))
	return out
}

// keep caches a new answer that parses.
func (l *Loader) keep(address string, got, had Cached) Layer {
	out := layerOf(address, got.Body)
	if _, _, err := Parse(got.Body); err != nil || l.Cache == nil || string(got.Body) == string(had.Body) && got.ETag == had.ETag {
		return out
	}
	if err := l.Cache.Put(address, got); err != nil {
		out.Notes = append(out.Notes, fmt.Sprintf("shared %s could not be cached: %v", address, err))
	}
	return out
}

// client sends no cookie and no login, and follows a redirect only to an https address.
func (l *Loader) client() *http.Client {
	return &http.Client{Transport: l.Transport, Timeout: fetchTimeout, CheckRedirect: checkRedirect}
}

func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > maxRedirects {
		return errors.New("too many redirects")
	}
	return CheckAddress(req.URL.String())
}

func (l *Loader) fetch(ctx context.Context, address string, had Cached, cached bool) (Cached, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return Cached{}, err
	}
	if cached && had.ETag != "" {
		req.Header.Set(headerMatch, had.ETag)
	}
	res, err := l.client().Do(req)
	if err != nil {
		return Cached{}, err
	}
	defer func() { _ = res.Body.Close() }()
	return answer(res, had, cached)
}

func answer(res *http.Response, had Cached, cached bool) (Cached, error) {
	switch {
	case res.StatusCode == http.StatusNotModified && cached:
		return had, nil
	case res.StatusCode != http.StatusOK:
		return Cached{}, fmt.Errorf("it answered HTTP %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, MaxBytes+1))
	if err != nil {
		return Cached{}, err
	}
	if len(body) > MaxBytes {
		return Cached{}, fmt.Errorf("it is larger than %d bytes", MaxBytes)
	}
	return Cached{ETag: res.Header.Get(headerETag), Body: body}, nil
}
