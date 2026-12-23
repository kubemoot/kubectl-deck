package routes

type Checker struct{}

func (c Checker) Check(ctx context.Context, probe bool, r Route) Result {
	return Result{}
}
