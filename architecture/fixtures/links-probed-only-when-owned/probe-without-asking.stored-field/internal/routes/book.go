package routes

func (b *Book) one(ctx context.Context, j Job) {
	checker := Checker{}
	for i := range results {
		results[i] = checker.Check(ctx, results[i].Route, j.Probe != nil && j.Probe(results[i].URL))
	}
}
