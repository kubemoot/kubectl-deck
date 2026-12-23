package routes

type Checker struct{}

func (c Checker) Check(ctx context.Context, r Route, ok bool) Result {
	return Result{}
}
