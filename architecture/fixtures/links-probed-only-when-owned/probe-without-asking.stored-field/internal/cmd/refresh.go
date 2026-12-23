package cmd

func (c *controller) Refresh() {
	c.reach(links[0].URL)
}
