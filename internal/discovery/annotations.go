// Package discovery builds menu entries from annotations already on the cluster: Homepage's
// gethomepage.dev/* names on Services, HTTPRoutes and Ingresses, and deck.kubemoot.org/* for what
// Homepage has no name for. The cluster's annotations are not trusted: anyone who can annotate an
// object controls its name, link and credential reference, so every value is validated, a
// credential may reach only the object's own namespace, and what is refused is reported, not
// guessed at.
package discovery

import annnames "github.com/kubemoot/kubectl-deck/internal/annotationnames"

// The annotation names are in the annotationnames package, which the annotate command prints from as well.
const (
	annEnabled     = annnames.Enabled
	annName        = annnames.Name
	annTags        = annnames.Tags
	annGroup       = annnames.Group
	annDescription = annnames.Description
	annHref        = annnames.Href
	annLocalPort   = annnames.LocalPort
	annTargetPort  = annnames.TargetPort
	annPath        = annnames.Path
	annUser        = annnames.User
	annCredential  = annnames.Credential
	annForward     = annnames.Forward
	annHost        = annnames.Host
)

const (
	trueValue    = annnames.EnabledValue
	minLocalPort = 1024
	maxLocalPort = 65535
	maxTextLen   = 253
)
