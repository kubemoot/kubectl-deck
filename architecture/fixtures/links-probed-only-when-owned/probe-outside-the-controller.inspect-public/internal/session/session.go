package session

type PageChecker interface {
	Note(ctx context.Context, address string) string
}

func (s *Session) open(ctx context.Context, link string) string {
	return s.Pages.Note(ctx, link)
}
