package routes

func (b *Book) one(ctx context.Context, j Job) {
	checker := Checker{Probe: b.probe}
	for i := range results {
		ok := j.Probe != nil
		results[i] = checker.Check(ctx, results[i].Route, ok)
	}
}
