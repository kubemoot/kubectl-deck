package routes

func httpRouteFor(u Object, q Query) (Route, bool) {
	r, ok := newRoute(u, q)
	if ok {
		if !discovery.AcceptedByAGateway(u) {
			r.reject("not accepted")
		}
	}
	return r, ok
}
