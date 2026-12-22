package discovery

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "drift", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestARowThatStillMatchesItsRenderedServiceIsNotDrift(t *testing.T) {
	if got := Drift("Grafana", fixture(t, "grafana-current.yaml")); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

func TestARenamedLabelIsReportedWithTheOldAndNewValues(t *testing.T) {
	got := Drift("Grafana", fixture(t, "grafana-renamed-label.yaml"))
	if len(got) != 1 {
		t.Fatalf("%v", got)
	}
	for _, want := range []string{"no Service matches", "Old: labels {app.kubernetes.io/name=grafana}", "New: rel-grafana", "app.kubernetes.io/name=grafana-server"} {
		if !strings.Contains(got[0], want) {
			t.Errorf("the report lacks %q: %s", want, got[0])
		}
	}
}

func TestARenamedPortIsReportedWithTheOldAndNewPorts(t *testing.T) {
	got := Drift("Grafana", fixture(t, "grafana-renamed-port.yaml"))
	if len(got) != 1 || !strings.Contains(got[0], "none of the ports") || !strings.Contains(got[0], "Old: ports service, http-web") || !strings.Contains(got[0], "8080") {
		t.Fatalf("%v", got)
	}
}

func TestAHeadlessServiceDoesNotSatisfyARow(t *testing.T) {
	headless := []byte("apiVersion: v1\nkind: Service\nmetadata:\n  name: x\n  labels:\n    app.kubernetes.io/name: grafana\nspec:\n  clusterIP: None\n  ports:\n    - name: service\n      port: 80\n")
	if got := Drift("Grafana", headless); len(got) != 1 {
		t.Fatalf("%v", got)
	}
}

func TestDriftOfAnUnknownRowOrAnEmptyRenderIsReported(t *testing.T) {
	if got := Drift("No Such Row", nil); len(got) != 1 || !strings.Contains(got[0], "no catalog row") {
		t.Fatalf("%v", got)
	}
	if got := Drift("Grafana", []byte("not: [valid")); len(got) != 1 || !strings.Contains(got[0], "the render holds no Service") {
		t.Fatalf("%v", got)
	}
}

func TestEveryCatalogRowRecordsWhereItWasConfirmed(t *testing.T) {
	sources := Sources()
	if len(sources) != len(catalog) {
		t.Fatalf("%d sources for %d rows", len(sources), len(catalog))
	}
	for _, s := range sources {
		checkSource(t, s)
	}
	for name := range sourceRefs {
		if rowNamed(name) == nil {
			t.Errorf("sources name a row that does not exist: %s", name)
		}
	}
}

// checkSource fails when a row's source is empty or names an address that is not https (or oci for a chart).
func checkSource(t *testing.T, s Source) {
	t.Helper()
	if len(s.Charts) == 0 && len(s.Manifests) == 0 && s.Note == "" {
		t.Errorf("%s has no chart, no manifest and no note saying why", s.Row)
	}
	for _, c := range s.Charts {
		checkChart(t, s.Row, c)
	}
	for _, m := range s.Manifests {
		if !strings.HasPrefix(m, "https://") {
			t.Errorf("%s: manifest %s is not an https address", s.Row, m)
		}
	}
}

func checkChart(t *testing.T, row string, c ChartRef) {
	t.Helper()
	if c.Repo == "" || c.Chart == "" || c.Version == "" {
		t.Errorf("%s: a chart needs a repository, a name and the version it was confirmed at: %+v", row, c)
	}
	if !strings.HasPrefix(c.Repo, "https://") && !strings.HasPrefix(c.Repo, "oci://") {
		t.Errorf("%s: %s is not an https or oci address", row, c.Repo)
	}
}
