package browser

func (o Opener) browserCommands(link string) [][]string {
	return browserArgv(os.Getenv("BROWSER"), link)
}

func (o Opener) startFirst(link string) error {
	for _, argv := range o.browserCommands(link) {
		_ = argv
	}
	argv := o.command(link)
	return start(argv)
}

func (o Opener) OpenFile(path string) error {
	if len(o.browserCommands("")) == 0 {
		if _, err := o.defaultBrowserCommand(path); err == nil {
			return nil
		}
		return o.openFileOnWSL(path)
	}
	return o.startFirst(path)
}
