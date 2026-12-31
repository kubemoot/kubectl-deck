package cmd

func (a *app) runUp(s *Session) error {
	if err := a.checkUpProduction(s); err != nil {
		return err
	}
	return a.upEntries(s)
}

func (a *app) checkUpProduction(s *Session) error {
	if s.Production() && !a.forward {
		return usageError{"needs --forward"}
	}
	return nil
}
