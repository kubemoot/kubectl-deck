package routes

func (b *Book) one(ctx context.Context, j Job) {
	checker := Checker{}
	for i := range results {
		ok := false
		results[i] = checker.Check(ctx, results[i].Route, ok)
	}
}
