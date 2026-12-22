package browser

func (o Opener) Open(raw string) error {
	clean, err := Validate(raw)
	return o.startFirst(clean)
}

func (o Opener) OpenFile(path string) error {
	link, err := fileURL(path)
	return o.openFileOnWSL(link)
}

func (o Opener) openFileOnWSL(path string) error { return o.startFirst(path) }

func (o Opener) startFirst(link string) error { return nil }
