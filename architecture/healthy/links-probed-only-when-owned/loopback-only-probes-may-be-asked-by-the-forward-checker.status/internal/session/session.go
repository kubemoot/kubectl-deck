package session

func (s *Session) open(ctx context.Context, link string) string {
	var c pagecheck.Checker
	if c.Status(ctx, link) == 404 {
		return s.Pages.Note(ctx, link)
	}
	return ""
}
