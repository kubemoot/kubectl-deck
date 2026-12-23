package cmd

func (c *controller) sweep(e entry.Entry) {
	c.runWith(c.reach, e)
}

func (c *controller) runWith(f func(string) int, e entry.Entry) {
	f(e.URL)
}
