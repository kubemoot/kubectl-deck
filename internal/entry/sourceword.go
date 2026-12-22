package entry

// The words a person reads for where an entry came from, in the list table, the detail pane and the docs. The JSON
// output keeps the finer Source values.
const (
	WordCatalog    = "catalog"
	WordAnnotation = "annotation"
	WordSettings   = "settings"
	WordOverride   = "override"
)

// annotated maps each discovered source to the kind of object that carries the annotation.
var annotated = map[string]string{
	SourceService:   "Service",
	SourceHTTPRoute: "HTTPRoute",
	SourceIngress:   "Ingress",
}

// SourceWord is where an entry came from, in a person's words: catalog, annotation (a Homepage or deck annotation on a
// Service, HTTPRoute or Ingress; deck lists a route or an ingress only when it is annotated), settings (your own
// entry) or override (a discovered entry you edited). A source it does not know is returned unchanged.
func SourceWord(source string) string {
	switch source {
	case SourceCatalog:
		return WordCatalog
	case SourceService, SourceHTTPRoute, SourceIngress:
		return WordAnnotation
	case SourceFile:
		return WordSettings
	case SourceOverridden:
		return WordOverride
	default:
		return source
	}
}

// SourceDetail is SourceWord with the object an annotation sits on, such as "annotation on HTTPRoute grafana".
func SourceDetail(source, name string) string {
	word := SourceWord(source)
	kind, ok := annotated[source]
	if !ok || name == "" {
		return word
	}
	return word + " on " + kind + " " + name
}
