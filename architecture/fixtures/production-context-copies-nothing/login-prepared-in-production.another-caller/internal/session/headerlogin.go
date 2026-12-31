package session

func (s *Session) chooseLogin(c Connection, e Entry, out *Opened) *Header {
	if e.PublicRoute {
		return nil
	}
	if s.Production() {
		s.dropLogin(c, e)
		return nil
	}
	return s.prepareLogin(c, e, out)
}

func (s *Session) copyAgain(c Connection, e Entry, out *Opened) {
	s.prepareLogin(c, e, out)
}

func (s *Session) openThroughLogin(c Connection, e Entry, out Opened) Opened {
	s.prepareLogin(c, e, &out)
	return out
}

func (s *Session) prepareLogin(c Connection, e Entry, out *Opened) *Header {
	res := c.Auth(e).Prepare(e)
	out.Hint = res.Hint
	return res.Header
}
