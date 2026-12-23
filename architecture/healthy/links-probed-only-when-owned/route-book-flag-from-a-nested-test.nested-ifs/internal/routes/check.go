package routes

type Checker struct{}

func (c Checker) Check(ctx context.Context, r Route, probe bool) Result {
	return Result{}
}
