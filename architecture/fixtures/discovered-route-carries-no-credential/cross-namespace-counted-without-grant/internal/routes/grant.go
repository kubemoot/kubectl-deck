package routes

const (
	condAccepted = "Accepted"
	condResolved = "ResolvedRefs"
)

func (r *Route) reject(why string) {
	r.Rejected = why
}

func acceptedByAGateway(u Object) bool {
	for _, conds := range parentsOfStatus(u) {
		if holds(conds, condAccepted) && holds(conds, condResolved) {
			return true
		}
	}
	return false
}

func (f *Finder) judgeGrant(r *Route, q Query) {
	if r.Namespace == q.Namespace {
		return
	}
	for _, g := range f.grants(q.Namespace) {
		if allows(g, r.Namespace, q.Service) {
			return
		}
	}
	r.reject("no ReferenceGrant")
}

func allows(g Object, namespace, service string) bool {
	return g.From == namespace && g.To == service
}
