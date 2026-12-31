package routes

func httpRouteFor(u Object, q Query) (Route, bool) {
	r, ok := newRoute(u, q)
	return r, ok
}
