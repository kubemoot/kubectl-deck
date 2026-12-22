package entry

import "testing"

func TestSourceWordUsesOneVocabulary(t *testing.T) {
	for source, want := range map[string]string{
		SourceCatalog: "catalog", SourceService: "annotation", SourceHTTPRoute: "annotation", SourceIngress: "annotation",
		SourceFile: "settings", SourceOverridden: "override", "future": "future", "": "",
	} {
		if got := SourceWord(source); got != want {
			t.Errorf("%q: %q, want %q", source, got, want)
		}
	}
}

func TestSourceDetailNamesTheObjectOfAnAnnotation(t *testing.T) {
	for _, c := range []struct{ source, name, want string }{
		{SourceHTTPRoute, "grafana", "annotation on HTTPRoute grafana"},
		{SourceService, "prom", "annotation on Service prom"},
		{SourceIngress, "argo", "annotation on Ingress argo"},
		{SourceIngress, "", "annotation"},
		{SourceCatalog, "grafana", "catalog"},
		{SourceFile, "wiki", "settings"},
		{SourceOverridden, "wiki", "override"},
	} {
		if got := SourceDetail(c.source, c.name); got != c.want {
			t.Errorf("%v: %q", c, got)
		}
	}
}

func TestCalledAnswersToTheShownAndTheDiscoveredName(t *testing.T) {
	e := Entry{Name: "Graphs", Key: "Grafana"}
	if !e.Called("Graphs") || !e.Called("Grafana") || e.Called("Other") || e.Called("") {
		t.Fatal("an entry answers to its name and the name it was discovered under")
	}
	if (Entry{Name: "Wiki"}).Called("") {
		t.Fatal("no name is empty")
	}
}
