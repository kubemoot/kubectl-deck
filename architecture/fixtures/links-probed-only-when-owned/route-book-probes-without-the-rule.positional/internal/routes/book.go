package routes

func (b *Book) one(ctx context.Context, j Job) {
	checker := Checker{Probe: b.probe}
	allowed := b.open
	for i := range results {
		results[i] = checker.Check(ctx, results[i].Route, allowed)
	}
}
