// Package annotationnames holds the annotation names deck and Homepage read on a Service, HTTPRoute or Ingress. Discovery
// reads these constants and the annotate command prints them, so no second list exists to drift. It imports nothing.
package annotationnames

// Homepage annotations, with the semantics Homepage gives them.
const (
	Enabled     = "gethomepage.dev/enabled"
	Name        = "gethomepage.dev/name"
	Group       = "gethomepage.dev/group"
	Description = "gethomepage.dev/description"
	Href        = "gethomepage.dev/href"
)

// deck's own annotations.
const (
	LocalPort  = "deck.kubemoot.org/local-port"
	TargetPort = "deck.kubemoot.org/target-port"
	Path       = "deck.kubemoot.org/path"
	User       = "deck.kubemoot.org/user"
	Credential = "deck.kubemoot.org/credential"
	Forward    = "deck.kubemoot.org/forward"
	Host       = "deck.kubemoot.org/host"
	Tags       = "deck.kubemoot.org/tags"
)

// EnabledValue is the value of Enabled that puts an object in the menu, and of Forward that forwards a Service.
const EnabledValue = "true"
