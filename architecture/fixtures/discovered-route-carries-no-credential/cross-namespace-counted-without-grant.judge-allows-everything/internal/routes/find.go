package routes

// Find lists the routes to the Service and judges each.
func (f *Finder) Find(q Query) []Result {
	var out []Route
	for _, s := range sources {
		for _, item := range f.items(s) {
			if r, ok := s.build(item, q); ok {
				f.judgeGrant(&r, q)
				out = append(out, r)
			}
		}
	}
	return f.finish(out, q)
}
