package discovery

func (d Discoverer) publish(u Object, e Entry, res *Result) {
	if why := d.judgeRoute(u); why != "" {
		e = notUsed(e, why)
	}
	res.Entries = append(res.Entries, e)
	res.noteBackends(u)
}
