package entry

import (
	"regexp"
	"strings"
	"testing"
)

const (
	nameGrafana = "Grafana"
	nsMonitor   = "monitoring"
)

var dnsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

func TestSlugFoldsNamesToDNSLabels(t *testing.T) {
	cases := map[string]string{
		nameGrafana:             "grafana",
		"Kubernetes Dashboard":  "kubernetes-dashboard",
		"  Argo   CD  ":         "argo-cd",
		"Crème brûlée":          "creme-brulee",
		"Zażółć gęślą":          "zazo-c-gesla", // a letter with no decomposition (ł) is a separator
		"ＡＢＣ１２３":                "abc123",
		"a--b__c..d":            "a-b-c-d",
		"--lead and trail--":    "lead-and-trail",
		"Grafana 你好 prod":       "grafana-prod",
		"OpenSearch Dashboards": "opensearch-dashboards",
	}
	for in, want := range cases {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSlugFallsBackToAStableHashWhenNothingIsLeft(t *testing.T) {
	for _, name := range []string{"", "   ", "你好", "!!!", "---", "́̂"} {
		got := Slug(name)
		if !strings.HasPrefix(got, fallbackPrefix+"-") || !dnsLabel.MatchString(got) {
			t.Errorf("Slug(%q) = %q, want %s-<hash>", name, got, fallbackPrefix)
		}
		if again := Slug(name); again != got {
			t.Errorf("Slug(%q) is not stable: %q then %q", name, got, again)
		}
	}
	if Slug("你好") == Slug("世界") {
		t.Error("two different names with no letters share one slug")
	}
}

func TestSlugIsAtMost63CharactersAndNeverEndsInAHyphen(t *testing.T) {
	long := strings.Repeat("a", 62) + " b"
	got := Slug(long)
	if len(got) > maxLabel || strings.HasSuffix(got, "-") || !dnsLabel.MatchString(got) {
		t.Errorf("Slug of a long name = %q (%d)", got, len(got))
	}
	if got := Slug(strings.Repeat("x", 500)); len(got) != maxLabel {
		t.Errorf("len = %d, want %d", len(got), maxLabel)
	}
}

func TestSlugOfHostileNamesIsAlwaysADNSLabel(t *testing.T) {
	hostile := []string{
		"evil.example.com", "a/b?c=d#e", "x@y:z", "<script>alert(1)</script>", "../../etc/passwd",
		"a\x00b", "a\r\nHost: evil", "xn--bcher-kva", "%2e%2e", "\u202egnp.exe", "grafana.localhost", "[::1]",
		"a\u0000́b", strings.Repeat("́", 100) + "z",
	}
	for _, name := range hostile {
		got := Slug(name)
		if !dnsLabel.MatchString(got) || len(got) > maxLabel || strings.Contains(got, "--") {
			t.Errorf("Slug(%q) = %q is not a plain DNS label", name, got)
		}
	}
}

func fwd(name, ns string) Entry {
	return Entry{Name: name, Kind: KindForward, Namespace: ns, Target: "svc/" + strings.ToLower(name), RemotePort: "80"}
}

func slugs(es []Entry) []string {
	out := make([]string, len(es))
	for i, e := range es {
		out[i] = e.Slug
	}
	return out
}

func TestAssignSlugsLeavesDistinctNamesAlone(t *testing.T) {
	es := []Entry{fwd(nameGrafana, nsMonitor), fwd("Headlamp", "headlamp")}
	AssignSlugs(es)
	if got := slugs(es); got[0] != "grafana" || got[1] != "headlamp" {
		t.Errorf("slugs = %v", got)
	}
}

func TestAssignSlugsAddsTheNamespaceThenAHash(t *testing.T) {
	es := []Entry{fwd(nameGrafana, nsMonitor), fwd("grafana!", "team-a"), fwd("GRAFANA", "team-a")}
	es[2].Target = "svc/other"
	AssignSlugs(es)
	got := slugs(es)
	if got[0] != "grafana-monitoring" || !strings.HasPrefix(got[1], "grafana-team-a-") || !strings.HasPrefix(got[2], "grafana-team-a-") {
		t.Fatalf("slugs = %v", got)
	}
	if got[1] == got[2] {
		t.Errorf("the two entries of one namespace share %q", got[1])
	}
}

func TestAssignSlugsDoesNotDependOnTheOrder(t *testing.T) {
	a := []Entry{fwd(nameGrafana, "one"), fwd("grafana", "two"), fwd("Other", "")}
	b := []Entry{a[2], a[1], a[0]}
	AssignSlugs(a)
	AssignSlugs(b)
	if a[0].Slug != b[2].Slug || a[1].Slug != b[1].Slug || a[2].Slug != b[0].Slug {
		t.Errorf("order changed the slugs: %v and %v", slugs(a), slugs(b))
	}
}

func TestAssignSlugsKeepsIdenticalEntriesApartAndEveryOneUnique(t *testing.T) {
	es := []Entry{fwd(nameGrafana, nsMonitor), fwd(nameGrafana, nsMonitor), fwd(nameGrafana, nsMonitor)}
	AssignSlugs(es)
	seen := map[string]bool{}
	for _, s := range slugs(es) {
		if seen[s] || !dnsLabel.MatchString(s) || len(s) > maxLabel {
			t.Fatalf("slugs = %v", slugs(es))
		}
		seen[s] = true
	}
}

func TestAssignSlugsWithNoNamespaceUsesAHash(t *testing.T) {
	es := []Entry{fwd("A b", ""), fwd("a-b", "")}
	es[1].Target = "svc/z"
	AssignSlugs(es)
	if es[0].Slug == es[1].Slug || !strings.HasPrefix(es[0].Slug, "a-b-") {
		t.Errorf("slugs = %v", slugs(es))
	}
}

func TestAssignSlugsLongNamesStayInALabel(t *testing.T) {
	long := strings.Repeat("n", 80)
	es := []Entry{fwd(long, strings.Repeat("s", 80)), fwd(long+"!", strings.Repeat("s", 80))}
	es[1].Target = "svc/z"
	AssignSlugs(es)
	for _, e := range es {
		if len(e.Slug) > maxLabel || !dnsLabel.MatchString(e.Slug) {
			t.Errorf("slug %q (%d)", e.Slug, len(e.Slug))
		}
	}
	if es[0].Slug == es[1].Slug {
		t.Error("slugs are equal")
	}
}

func TestAssignSlugsIgnoresWhatIsNotShownOrNotOnItsOwnHost(t *testing.T) {
	link := Entry{Name: nameGrafana, Kind: KindURL, URL: "https://x.example"}
	plain := fwd(nameGrafana, "a")
	plain.Host = HostLocalhost
	elsewhere := fwd(nameGrafana, "b")
	elsewhere.Elsewhere = true
	mine := fwd(nameGrafana, nsMonitor)
	es := []Entry{link, plain, elsewhere, mine}
	AssignSlugs(es)
	if es[0].Slug != "" || es[1].Slug != "" || es[2].Slug != "" {
		t.Errorf("slugs = %v", slugs(es))
	}
	if es[3].Slug != "grafana" {
		t.Errorf("the one shown entry has %q, want grafana", es[3].Slug)
	}
}

func TestHostLabel(t *testing.T) {
	e := fwd("Grafana Prod", nsMonitor)
	if got := e.HostLabel(); got != "grafana-prod" {
		t.Errorf("no slug yet: %q", got)
	}
	e.Slug = "grafana-monitoring"
	if got := e.HostLabel(); got != "grafana-monitoring" {
		t.Errorf("assigned: %q", got)
	}
	e.Host = HostEntry
	if got := e.HostLabel(); got != "grafana-monitoring" {
		t.Errorf("host entry: %q", got)
	}
	e.Host = HostLocalhost
	if got := e.HostLabel(); got != "" {
		t.Errorf("host localhost: %q, want none", got)
	}
}

func TestValidHost(t *testing.T) {
	for h, want := range map[string]bool{"": true, HostLocalhost: true, HostEntry: true, "LOCALHOST": false, "127.0.0.1": false, "evil.example": false} {
		if got := ValidHost(h); got != want {
			t.Errorf("ValidHost(%q) = %v", h, got)
		}
	}
}

func TestAssignSlugsDoesNotDependOnTheOrderEvenForEntriesThatDifferOnlyInContextPathOrLocalPort(t *testing.T) {
	base := fwd(nameGrafana, nsMonitor)
	a, b, c := base, base, base
	a.Context, b.Path, c.LocalPort = "prod", "/d", 3000
	forward := []Entry{base, a, b, c}
	reversed := []Entry{c, b, a, base}
	AssignSlugs(forward)
	AssignSlugs(reversed)
	for i := range forward {
		if forward[i].Slug != reversed[len(reversed)-1-i].Slug {
			t.Fatalf("order changed the slugs: %v and %v", slugs(forward), slugs(reversed))
		}
	}
	if !uniqueLabels(slugs(forward)) {
		t.Errorf("slugs are not unique: %v", slugs(forward))
	}
}

func TestAssignSlugsNumbersEntriesEqualInEveryFieldInAFixedOrderWithoutTakingAnotherEntrysSlug(t *testing.T) {
	// Two identical "x" entries are numbered; a third entry is named "x 1", whose own slug is x-1.
	twin := fwd("x", nsMonitor)
	taken := fwd("x 1", "other")
	es := []Entry{twin, twin, taken}
	AssignSlugs(es)
	if !uniqueLabels(slugs(es)) {
		t.Fatalf("slugs are not unique: %v", slugs(es))
	}
	if es[2].Slug != "x-1" {
		t.Errorf("an entry with a slug of its own keeps it: %v", slugs(es))
	}
	again := []Entry{taken, twin, twin}
	AssignSlugs(again)
	if again[0].Slug != "x-1" || !uniqueLabels(slugs(again)) {
		t.Errorf("%v", slugs(again))
	}
}

func TestAssignSlugsKeepsAHiddenEntryCounting(t *testing.T) {
	hidden := fwd(nameGrafana, "a")
	hidden.Hide = true
	es := []Entry{hidden, fwd("grafana", "b")}
	AssignSlugs(es)
	if es[1].Slug != "grafana-b" {
		t.Errorf("hiding an entry must not rename another: %v", slugs(es))
	}
}

func TestAHashThatEqualsAnotherSlugIsStillUnique(t *testing.T) {
	a, b := fwd("n", ""), fwd("N!", "")
	b.Target = "svc/other"
	clash := fwd("n-"+shortHash(stableKey(a)), "z")
	es := []Entry{a, b, clash}
	AssignSlugs(es)
	if !uniqueLabels(slugs(es)) {
		t.Errorf("slugs are not unique: %v", slugs(es))
	}
}

func uniqueLabels(labels []string) bool {
	seen := map[string]bool{}
	for _, l := range labels {
		if seen[l] || !dnsLabel.MatchString(l) || len(l) > maxLabel {
			return false
		}
		seen[l] = true
	}
	return true
}
