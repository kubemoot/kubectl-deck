package browser

func (o Opener) Open(raw string) error {
	clean, err := Validate(raw)
	return o.launch(clean)
}

func (o Opener) OpenFile(path string) error {
	link, err := fileURL(path)
	return o.launch(link)
}

func (o Opener) launch(link string) error { return o.start(link) }

func (o Opener) start(link string) error { return nil }
