package browser

func (o Opener) Open(raw string) error {
	clean, err := Validate(raw)
	return o.startFirst(clean)
}

func (o Opener) startFirst(link string) error { return nil }
