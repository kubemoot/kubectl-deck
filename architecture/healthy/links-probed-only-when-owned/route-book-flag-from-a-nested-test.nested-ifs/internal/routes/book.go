package routes

func (b *Book) one(ctx context.Context, j Job) {
	checker := Checker{}
	for i := range results {
		ok := false
		if j.Probe != nil {
			if j.Probe(results[i].URL) {
				ok = true
			}
		}
		results[i] = checker.Check(ctx, results[i].Route, ok)
	}
}
