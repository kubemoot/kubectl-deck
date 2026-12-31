package cmd

func (a *app) runUp(s *Session) error {
	if err := a.upEntries(s); err != nil {
		return err
	}
	return a.checkUpProduction(s)
}

func (a *app) checkUpProduction(s *Session) error {
	if s.Production() && !a.forward {
		return usageError{"needs --forward"}
	}
	return nil
}
