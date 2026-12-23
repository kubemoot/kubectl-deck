package menu

func Warm(ctx context.Context, x *Holder, a string) string {
	return x.Pages.Note(ctx, a)
}
