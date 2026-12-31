package discovery

func linkEntry(e Entry, href string, to Behind) Entry {
	e.Kind = KindURL
	e.URL = href
	return e
}
