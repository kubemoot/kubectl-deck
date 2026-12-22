package discovery

import (
	"bytes"
	"fmt"
	"sort"
	"strings"

	"sigs.k8s.io/yaml"
)

// ChartRef is where a row was confirmed in a Helm chart: the repository (an https address, or an oci:// reference that
// names the chart itself), the chart's name, the version it was confirmed at, and the values the row needs the chart to
// be installed with. The weekly drift check renders the chart at the latest version with the same values.
type ChartRef struct {
	Repo    string
	Chart   string
	Version string
	Set     []string // --set arguments, such as dashboard.enabled=true
	Release string   // the release name the app is documented with, when a row matches by it; "rel" when empty
}

// Source is everything the drift check renders for one catalog row. A row with neither a chart nor a manifest says why
// in Note: its Service is made by code, not by a chart or a file that can be rendered.
type Source struct {
	Row       string
	Charts    []ChartRef
	Manifests []string // https addresses of YAML files, such as a minikube addon's Service
	Note      string
}

// Sources returns the recorded source of every catalog row, in catalog order.
func Sources() []Source {
	out := make([]Source, 0, len(catalog))
	for i := range catalog {
		s := sourceRefs[catalog[i].name]
		s.Row = catalog[i].name
		out = append(out, s)
	}
	return out
}

// Spec is what a row looks for, in the words the drift report uses for the old value.
func Spec(row string) string {
	for i := range catalog {
		if catalog[i].name == row {
			a := &catalog[i]
			var rules []string
			for _, r := range a.match {
				rules = append(rules, ruleText(r))
			}
			return fmt.Sprintf("labels %s; ports %s", strings.Join(rules, " or "), strings.Join(a.ports, ", "))
		}
	}
	return ""
}

func ruleText(r rule) string {
	var parts []string
	keys := make([]string, 0, len(r.labels))
	for k := range r.labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		parts = append(parts, k+"="+r.labels[k])
	}
	if r.nameIs != "" {
		parts = append(parts, "name="+r.nameIs)
	}
	if r.nameSuffix != "" {
		parts = append(parts, "name ends "+r.nameSuffix)
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// maxListed bounds the Services a report lists, so a chart with many does not fill an issue.
const maxListed = 12

// renderedService is a Service read from rendered YAML.
type renderedService struct {
	Name     string
	Labels   map[string]string
	Ports    []string // names and numbers
	Headless bool
}

func (s renderedService) text() string {
	keys := make([]string, 0, len(s.Labels))
	for k := range s.Labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var l []string
	for _, k := range keys {
		l = append(l, k+"="+s.Labels[k])
	}
	return fmt.Sprintf("%s {%s} ports %s", s.Name, strings.Join(l, ", "), strings.Join(s.Ports, ", "))
}

type renderedDoc struct {
	Kind     string `json:"kind"`
	Metadata struct {
		Name   string            `json:"name"`
		Labels map[string]string `json:"labels"`
	} `json:"metadata"`
	Spec struct {
		ClusterIP string `json:"clusterIP"`
		Ports     []struct {
			Name string `json:"name"`
			Port int    `json:"port"`
		} `json:"ports"`
	} `json:"spec"`
}

// servicesIn reads the Services of a rendered, multi-document YAML stream. A document that is not YAML is skipped: a
// chart's NOTES or a template comment is not a Service.
func servicesIn(rendered []byte) []renderedService {
	var out []renderedService
	for _, doc := range bytes.Split(rendered, []byte("\n---")) {
		var d renderedDoc
		if yaml.Unmarshal(doc, &d) != nil || d.Kind != "Service" {
			continue
		}
		s := renderedService{Name: d.Metadata.Name, Labels: d.Metadata.Labels, Headless: d.Spec.ClusterIP == headlessIP}
		for _, p := range d.Spec.Ports {
			if p.Name != "" {
				s.Ports = append(s.Ports, p.Name)
			}
			s.Ports = append(s.Ports, fmt.Sprint(p.Port))
		}
		out = append(out, s)
	}
	return out
}

// Drift checks that a row still finds its Service in what a chart or a manifest renders now: some Service that is not
// headless matches one of the row's rules, and has one of the row's ports by name or number. The path cannot be known
// from a render and is not checked. It returns one line per problem, each with the old value the row holds and the new
// values the render has, and nothing when the row still matches.
func Drift(row string, rendered []byte) []string {
	a := rowNamed(row)
	if a == nil {
		return []string{"no catalog row is named " + row}
	}
	services := servicesIn(rendered)
	var matched []renderedService
	for _, s := range services {
		if appForRow(a, s) {
			matched = append(matched, s)
		}
	}
	if len(matched) == 0 {
		return []string{fmt.Sprintf("no Service matches. Old: %s. New: %s", Spec(row), describe(services))}
	}
	for _, s := range matched {
		if hasPort(a, s) {
			return nil
		}
	}
	return []string{fmt.Sprintf("a Service matches but has none of the ports. Old: ports %s. New: %s", strings.Join(a.ports, ", "), describe(matched))}
}

func rowNamed(row string) *app {
	for i := range catalog {
		if catalog[i].name == row {
			return &catalog[i]
		}
	}
	return nil
}

func appForRow(a *app, s renderedService) bool {
	if s.Headless {
		return false
	}
	for _, r := range a.match {
		if r.matches(s.Name, s.Labels) {
			return true
		}
	}
	return false
}

func hasPort(a *app, s renderedService) bool {
	for _, want := range a.ports {
		for _, have := range s.Ports {
			if want == have {
				return true
			}
		}
	}
	return false
}

func describe(services []renderedService) string {
	if len(services) == 0 {
		return "the render holds no Service"
	}
	var lines []string
	for _, s := range services {
		if !s.Headless && len(lines) < maxListed {
			lines = append(lines, s.text())
		}
	}
	return strings.Join(lines, "; ")
}
