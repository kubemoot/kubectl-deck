package routes

func (b *Book) one(ctx context.Context, j Job) {
	checker := Checker{}
	for i := range results {
		ok := j.Probe != nil && j.Probe(results[i].URL)
		if b.force {
			ok = true
		}
		results[i] = checker.Check(ctx, results[i].Route, ok)
	}
}
