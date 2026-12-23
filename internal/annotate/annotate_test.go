package annotate

import (
	"os/exec"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"
)

const (
	nsTeam      = "team"
	svcGrafana  = "svc/grafana"
	keyName     = "gethomepage.dev/name"
	keyPort     = "deck.kubemoot.org/target-port"
	keyEnabled  = "gethomepage.dev/enabled"
	keyCred     = "deck.kubemoot.org/credential"
	hostileText = "a \"quoted\" \\ name\nwith: a newline\x1b[2J # not a comment ' and $(id)"
)

func grafana() Request {
	return Request{
		Object: svcGrafana, Namespace: nsTeam,
		Suggest: Suggestion{Name: "Grafana", Group: "Monitoring", Description: "Dashboards", TargetPort: "http", Path: "/d/home", User: "admin"},
		Notes:   []string{"port http: HTTP 200 text/html in 4 ms"},
	}
}

func TestYAMLGolden(t *testing.T) {
	want := `# kubectl deck annotate svc/grafana -n team: review, then add to the object's metadata
# port http: HTTP 200 text/html in 4 ms
metadata:
  annotations:
    gethomepage.dev/enabled: "true"
    gethomepage.dev/name: "Grafana"
    gethomepage.dev/group: "Monitoring"
    gethomepage.dev/description: "Dashboards"
    deck.kubemoot.org/target-port: "http"
    deck.kubemoot.org/path: "/d/home"
    deck.kubemoot.org/user: "admin"
    # deck.kubemoot.org/credential: use one of secret:<name>/<key> or token:<serviceaccount>; deck never reads or fills it
`
	if got := YAML(grafana()); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestCommandGolden(t *testing.T) {
	want := `# kubectl deck annotate svc/grafana -n team: review, then add to the object's metadata
# port http: HTTP 200 text/html in 4 ms
kubectl annotate svc/grafana -n team gethomepage.dev/enabled=true gethomepage.dev/name=Grafana gethomepage.dev/group=Monitoring gethomepage.dev/description=Dashboards deck.kubemoot.org/target-port=http deck.kubemoot.org/path=/d/home deck.kubemoot.org/user=admin
`
	if got := Command(grafana()); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

// annotationsOf parses the YAML block the way kubectl would and returns metadata.annotations.
func annotationsOf(t *testing.T, text string) map[string]string {
	t.Helper()
	var doc struct {
		Metadata struct {
			Annotations map[string]string `json:"annotations"`
		} `json:"metadata"`
	}
	if err := yaml.UnmarshalStrict([]byte(text), &doc); err != nil {
		t.Fatalf("not YAML: %v\n%s", err, text)
	}
	return doc.Metadata.Annotations
}

func TestYAMLHostileValuesStayOneStringEach(t *testing.T) {
	req := grafana()
	req.Suggest.Name, req.Suggest.Description = hostileText, hostileText
	req.Notes = []string{hostileText}
	got := annotationsOf(t, YAML(req))
	if len(got) != 7 {
		t.Fatalf("the hostile text added or dropped a key: %v", got)
	}
	for _, key := range []string{keyName, "gethomepage.dev/description"} {
		v := got[key]
		if strings.ContainsAny(v, "\n\x1b") || !strings.Contains(v, `a "quoted" \ name with: a newline`) {
			t.Errorf("%s = %q", key, v)
		}
	}
	if strings.Count(YAML(req), "\n") != 12 {
		t.Errorf("a value or note broke onto another line:\n%s", YAML(req))
	}
}

func TestYAMLValuesThatLookLikeOtherTypesStayStrings(t *testing.T) {
	req := Request{Object: svcGrafana, Namespace: nsTeam, Suggest: Suggestion{Name: "123", Description: "null", TargetPort: "8080", Group: "yes"}}
	got := annotationsOf(t, YAML(req))
	if got[keyName] != "123" || got["gethomepage.dev/description"] != "null" || got[keyPort] != "8080" || got["gethomepage.dev/group"] != "yes" || got[keyEnabled] != "true" {
		t.Fatalf("%v", got)
	}
}

func TestExistingValuesPrintAsTheyAreWithACommentWhereDeckDiffers(t *testing.T) {
	req := grafana()
	req.Existing = map[string]string{keyEnabled: "true", keyName: "Graphs", keyPort: "http", "gethomepage.dev/href": "https://g.example", keyCred: "secret:g/pw", "unrelated/key": "x"}
	out := YAML(req)
	if !strings.Contains(out, `gethomepage.dev/name: "Graphs"  # deck suggests "Grafana"`) {
		t.Errorf("a differing value shows without its comment:\n%s", out)
	}
	if strings.Contains(out, `target-port: "http"  #`) || strings.Contains(out, "unrelated") {
		t.Errorf("an equal or unrelated value was commented or shown:\n%s", out)
	}
	if !strings.Contains(out, `gethomepage.dev/href: "https://g.example"`) || !strings.Contains(out, `credential: "secret:g/pw"`) {
		t.Errorf("an existing href or credential was dropped:\n%s", out)
	}
	if strings.Contains(out, "# deck.kubemoot.org/credential:") {
		t.Errorf("the placeholder prints though the object holds a credential:\n%s", out)
	}
	got := annotationsOf(t, out)
	if got[keyName] != "Graphs" || got["gethomepage.dev/group"] != "Monitoring" {
		t.Fatalf("%v", got)
	}
}

func TestCommandSetsOnlyWhatIsMissingAndNamesTheRest(t *testing.T) {
	req := grafana()
	req.Existing = map[string]string{keyEnabled: "true", keyName: "Graphs"}
	out := Command(req)
	if strings.Contains(out, keyEnabled+"=") || strings.Contains(out, keyName+"=") {
		t.Errorf("the command sets a key the object holds:\n%s", out)
	}
	if !strings.Contains(out, `# gethomepage.dev/name is "Graphs" and deck suggests "Grafana"; add --overwrite to change it`) {
		t.Errorf("%s", out)
	}
	if !strings.Contains(out, "gethomepage.dev/group=Monitoring") {
		t.Errorf("%s", out)
	}
}

func TestCommandWithNothingToAdd(t *testing.T) {
	req := Request{Object: svcGrafana, Namespace: nsTeam, Existing: map[string]string{keyEnabled: "true"}}
	out := Command(req)
	if strings.Contains(out, "kubectl annotate") || !strings.Contains(out, "nothing to add") {
		t.Fatalf("%s", out)
	}
}

func TestCommandQuotesHostileValuesForAShell(t *testing.T) {
	req := grafana()
	req.Suggest.Name = hostileText
	req.Suggest.Description = "it's $(touch /tmp/x); `id` & more"
	req.Namespace = "ns; rm -rf /"
	req.Object = "svc/a b"
	out := Command(req)
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 {
		t.Fatalf("the command or a note broke across lines:\n%s", out)
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	words := shellWords(t, lines[2])
	if strings.Join(words[:5], "|") != "kubectl|annotate|svc/a b|-n|ns; rm -rf /" {
		t.Fatalf("%q", words)
	}
	if !slices.Contains(words, "gethomepage.dev/description=it's $(touch /tmp/x); `id` & more") {
		t.Fatalf("the description did not survive the shell as one word: %q", words)
	}
}

// shellWords has sh split the line into words with printf, so nothing in it runs: the line is passed as data to a
// function that only prints its arguments.
func shellWords(t *testing.T, line string) []string {
	t.Helper()
	script := "kubectl() { for a in \"$@\"; do printf '%s\\n' \"$a\"; done; }\n" + line + "\n"
	out, err := exec.Command("sh", "-c", script).Output()
	if err != nil {
		t.Fatal(err)
	}
	return append([]string{"kubectl"}, strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")...)
}

func TestShellQuote(t *testing.T) {
	cases := map[string]string{
		"plain-1.2/x:y=z": "plain-1.2/x:y=z",
		"":                "''",
		"a b":             "'a b'",
		"it's":            `'it'\''s'`,
		"$(id)":           "'$(id)'",
		"a;b":             "'a;b'",
		"~":               "'~'",
		"é":               "'é'",
	}
	for in, want := range cases {
		if got := ShellQuote(in); got != want {
			t.Errorf("ShellQuote(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestQuoteYAMLRoundTrips(t *testing.T) {
	for _, in := range []string{"", "true", "a: b", "- x", "# c", `q"q`, `b\s`, "tab\there", "é ü 日本", "line\nbreak"} {
		var out string
		if err := yaml.Unmarshal([]byte("v: "+QuoteYAML(in)), &struct {
			V *string `json:"v"`
		}{&out}); err != nil || out != in {
			t.Errorf("%q came back as %q (%v)", in, out, err)
		}
	}
}

func TestItemsEmptySuggestionsAreLeftOut(t *testing.T) {
	items := Items(Request{Object: svcGrafana, Namespace: nsTeam, Suggest: Suggestion{Name: "x"}})
	if len(items) != 2 || items[0].Key != keyEnabled || items[1].Key != keyName {
		t.Fatalf("%+v", items)
	}
	if items[1].Differs() {
		t.Fatal("a new item does not differ")
	}
}

func TestExistingValuesShowCleanedToOneLine(t *testing.T) {
	req := grafana()
	req.Existing = map[string]string{keyName: "two  spaces\nand\x1b[2J a line"}
	out := YAML(req)
	if !strings.Contains(out, `gethomepage.dev/name: "two spaces and[2J a line"  # deck suggests "Grafana"`) {
		t.Fatalf("%s", out)
	}
}

func TestAnExistingHostAnnotationPrintsAndAnAbsentOneDoesNot(t *testing.T) {
	const keyHost = "deck.kubemoot.org/host"
	req := grafana()
	if strings.Contains(YAML(req), keyHost) {
		t.Errorf("deck suggests no host:\n%s", YAML(req))
	}
	req.Existing = map[string]string{keyHost: "localhost"}
	if got := annotationsOf(t, YAML(req)); got[keyHost] != "localhost" {
		t.Errorf("the object's host annotation was dropped: %v", got)
	}
}
