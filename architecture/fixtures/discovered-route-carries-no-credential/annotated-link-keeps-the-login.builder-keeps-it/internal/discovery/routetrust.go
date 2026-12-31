package discovery

const (
	condAccepted = "Accepted"
	condResolved = "ResolvedRefs"
	keyParents   = "parentRefs"
)

func AcceptedByAGateway(u Object) bool {
	for _, p := range parentsOfStatus(u) {
		if listedParent(u, p) && currentlyTrue(p, condAccepted, u.Generation) && currentlyTrue(p, condResolved, u.Generation) {
			return true
		}
	}
	return false
}

func listedParent(u Object, p Parent) bool {
	return contains(u.Spec[keyParents], p.Ref)
}

func currentlyTrue(p Parent, kind string, generation int64) bool {
	c := p.Condition(kind)
	return c["observedGeneration"] == generation && c["status"] == "True"
}

func GrantAllows(g Object, namespace, service string) bool {
	return g.From == namespace && g.To == service
}

func (d Discoverer) judgeRoute(u Object) string {
	if !AcceptedByAGateway(u) {
		return "not accepted"
	}
	for _, b := range backends(u) {
		if !anyGrant(d.grants(b.Namespace), func(g Object) bool { return GrantAllows(g, u.Namespace, b.Name) }) {
			return "no ReferenceGrant"
		}
	}
	return ""
}
