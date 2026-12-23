package session

func (s *Session) warm(ctx context.Context, a string) string {
	return s.Pages.Note(ctx, a)
}
