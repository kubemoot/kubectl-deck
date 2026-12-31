package cmd

func (a *app) runUp(s *Session) error {
	return a.upEntries(s)
}

func (a *app) checkUpProduction(s *Session) error {
	if s.Production() && !a.forward {
		return usageError{"needs --forward"}
	}
	return nil
}
