package session

func (s *Session) open(ctx context.Context, link string) int {
	return pagecheck.Reach(ctx, link)
}
