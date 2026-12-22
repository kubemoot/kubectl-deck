package browser

func (o Opener) fromEnv(link string) [][]string {
	return browserArgv(os.Getenv("BROWSER"), link)
}

func (o Opener) startFirst(link string) error {
	for _, argv := range o.fromEnv(link) {
		_ = argv
	}
	argv := o.command(link)
	return start(argv)
}

func (o Opener) OpenFile(path string) error {
	if len(o.fromEnv("")) == 0 {
		if o.openFileOnWSL(path) == nil {
			return nil
		}
		_, _ = o.defaultBrowserCommand(path)
	}
	return o.startFirst(path)
}
