// Package discovery builds menu entries from annotations already on the cluster: Homepage's
// gethomepage.dev/* names on Services, HTTPRoutes and Ingresses, and deck.kubemoot.org/* for what
// Homepage has no name for. The cluster's annotations are not trusted: anyone who can annotate an
// object controls its name, link and credential reference, so every value is validated, a
// credential may reach only the object's own namespace, and what is refused is reported, not
// guessed at.
package discovery

// Homepage annotations, with the semantics Homepage gives them.
const (
	annEnabled     = "gethomepage.dev/enabled"
	annName        = "gethomepage.dev/name"
	annGroup       = "gethomepage.dev/group"
	annDescription = "gethomepage.dev/description"
	annHref        = "gethomepage.dev/href"
)

// deck's own annotations.
const (
	annLocalPort  = "deck.kubemoot.org/local-port"
	annTargetPort = "deck.kubemoot.org/target-port"
	annPath       = "deck.kubemoot.org/path"
	annUser       = "deck.kubemoot.org/user"
	annCredential = "deck.kubemoot.org/credential"
	annForward    = "deck.kubemoot.org/forward"
)

const (
	trueValue    = "true"
	minLocalPort = 1024
	maxLocalPort = 65535
	maxTextLen   = 253
)
