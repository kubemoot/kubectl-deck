package routes

func (r *Route) reject(why string) {
	r.Rejected = why
}

func (f *Finder) judgeGrant(r *Route, q Query) {
	if r.Namespace == q.Namespace {
		return
	}
	for _, g := range f.grants(q.Namespace) {
		if discovery.GrantAllows(g, r.Namespace, q.Service) {
			return
		}
	}
	r.reject("no ReferenceGrant")
}
