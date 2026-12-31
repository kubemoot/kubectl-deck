package discovery

func (d Discoverer) publish(u Object, e Entry, res *Result) {
	res.Entries = append(res.Entries, e)
	res.noteBackends(u)
}
