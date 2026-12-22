package browser

func (o Opener) Open(raw string) error {
	clean, err := Validate(raw)
	return o.startFirst(clean)
}

func (o Opener) OpenRaw(raw string) error {
	return o.openRaw(raw)
}

func (o Opener) openRaw(link string) error { return o.startFirst(link) }

func (o Opener) startFirst(link string) error { return nil }
