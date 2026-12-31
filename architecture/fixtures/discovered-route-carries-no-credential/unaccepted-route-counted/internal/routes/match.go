package routes

func httpRouteFor(u Object, q Query) (Route, bool) {
	r, ok := newRoute(u, q)
	if ok {
	}
	return r, ok
}
