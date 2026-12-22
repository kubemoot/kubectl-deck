package browser

func (o Opener) Open(raw string) error {
	clean, err := Validate(raw)
	return o.startFirst(clean)
}

func (o Opener) OpenRaw(raw string) error {
	return o.launch(raw)
}

func (o Opener) launch(link string) error { return o.start(link) }

func (o Opener) start(link string) error { return nil }

func (o Opener) startFirst(link string) error { return o.start(link) }
