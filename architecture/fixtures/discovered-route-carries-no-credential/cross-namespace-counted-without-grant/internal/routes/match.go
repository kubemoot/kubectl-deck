package routes

func httpRouteFor(u Object, q Query) (Route, bool) {
	r, ok := newRoute(u, q)
	if ok {
		if !acceptedByAGateway(u) {
			r.reject("not accepted")
		}
	}
	return r, ok
}
