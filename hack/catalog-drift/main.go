// Command catalog-drift renders what each catalog row was confirmed against, at the latest version, and reports a row
// that no longer finds its Service. It needs helm and network access; the weekly workflow and `make catalog-drift` run
// it. The check itself (discovery.Drift) is tested with fixtures in the discovery package.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/discovery"
	"github.com/kubemoot/kubectl-deck/internal/execx"
)

const (
	renderTimeout = 3 * time.Minute
	workers       = 4
	maxManifest   = 8 << 20
)

// result is what one source of one row came to.
type result struct {
	row, what string
	latest    string
	recorded  string
	problems  []string // drift: the row no longer matches
	failure   string   // the source could not be rendered or fetched
}

func main() {
	report := flag.String("report", "", "write the markdown report of the rows that drifted to this file")
	only := flag.String("row", "", "check only the row with this name")
	helm := flag.String("helm", "helm", "the helm program")
	flag.Parse()
	results := run(context.Background(), *helm, *only)
	md, drifted := summarize(results)
	_, _ = fmt.Fprint(os.Stdout, md)
	if *report != "" && drifted {
		if err := os.WriteFile(*report, []byte(md), 0o600); err != nil {
			_, _ = fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}
	if drifted {
		os.Exit(1)
	}
}

// job is one render: one chart or one manifest of one row.
type job struct {
	row      string
	chart    *discovery.ChartRef
	manifest string
}

func run(ctx context.Context, helm, only string) []result {
	var jobs []job
	for _, s := range discovery.Sources() {
		if only != "" && s.Row != only {
			continue
		}
		for i := range s.Charts {
			jobs = append(jobs, job{row: s.Row, chart: &s.Charts[i]})
		}
		for _, m := range s.Manifests {
			jobs = append(jobs, job{row: s.Row, manifest: m})
		}
	}
	out := make([]result, len(jobs))
	var wg sync.WaitGroup
	slots := make(chan struct{}, workers)
	for i := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			out[i] = check(ctx, helm, jobs[i])
		}()
	}
	wg.Wait()
	return out
}

func check(ctx context.Context, helm string, j job) result {
	ctx, cancel := context.WithTimeout(ctx, renderTimeout)
	defer cancel()
	if j.chart != nil {
		return checkChart(ctx, helm, j)
	}
	r := result{row: j.row, what: j.manifest}
	data, err := fetch(ctx, j.manifest)
	if err != nil {
		r.failure = err.Error()
		return r
	}
	r.problems = discovery.Drift(j.row, data)
	return r
}

func checkChart(ctx context.Context, helm string, j job) result {
	c := j.chart
	r := result{row: j.row, what: c.Chart + " from " + c.Repo, recorded: c.Version}
	release := c.Release
	if release == "" {
		release = "rel"
	}
	args := []string{"template", release}
	show := []string{"show", "chart"}
	if strings.HasPrefix(c.Repo, "oci://") {
		args, show = append(args, c.Repo), append(show, c.Repo)
	} else {
		args, show = append(args, c.Chart, "--repo", c.Repo), append(show, c.Chart, "--repo", c.Repo)
	}
	for _, s := range c.Set {
		args = append(args, "--set", s)
	}
	if meta, err := runHelm(ctx, helm, show); err == nil {
		r.latest = versionOf(meta)
	}
	rendered, err := runHelm(ctx, helm, args)
	if err != nil {
		r.failure = err.Error()
		return r
	}
	r.problems = discovery.Drift(j.row, rendered)
	return r
}

var versionLine = regexp.MustCompile(`(?m)^version:\s*(\S+)`)

func versionOf(chartYAML []byte) string {
	if m := versionLine.FindSubmatch(chartYAML); m != nil {
		return strings.Trim(string(m[1]), `"'`)
	}
	return ""
}

func runHelm(ctx context.Context, helm string, args []string) ([]byte, error) {
	out, err := execx.OS{Timeout: helmTimeout}.Output(ctx, append([]string{helm}, args...), "")
	if err != nil {
		return nil, fmt.Errorf("helm %s: %w", args[0], err)
	}
	return out, nil
}

// helmTimeout is the safety net for one helm call; the normal path ends when helm does.
const helmTimeout = 5 * time.Minute

func fetch(ctx context.Context, address string) ([]byte, error) {
	if !strings.HasPrefix(address, "https://") {
		return nil, errors.New("a manifest address must be https")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, http.NoBody)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %d", address, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxManifest))
}

// summarize writes the markdown report, and says whether any row drifted or could not be checked.
func summarize(results []result) (string, bool) {
	var b strings.Builder
	var drift, failed, ok int
	for _, r := range results {
		switch {
		case r.failure != "":
			failed++
		case len(r.problems) > 0:
			drift++
		default:
			ok++
		}
	}
	fmt.Fprintf(&b, "Catalog drift check: %d sources match, %d drifted, %d could not be rendered.\n\n", ok, drift, failed)
	for _, r := range results {
		switch {
		case len(r.problems) > 0:
			fmt.Fprintf(&b, "- **%s** (%s%s): %s\n", r.row, r.what, versions(r), strings.Join(r.problems, "; "))
		case r.failure != "":
			fmt.Fprintf(&b, "- **%s** (%s): could not be checked: %s\n", r.row, r.what, r.failure)
		}
	}
	return b.String(), drift+failed > 0
}

func versions(r result) string {
	if r.latest == "" && r.recorded == "" {
		return ""
	}
	return fmt.Sprintf(", recorded version %s, latest %s", orNone(r.recorded), orNone(r.latest))
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}
