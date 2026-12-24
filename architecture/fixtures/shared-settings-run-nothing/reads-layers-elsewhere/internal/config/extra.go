package config

func (f *File) extra() {
	for _, l := range f.Layers {
		use(l.File.Overrides)
	}
}
