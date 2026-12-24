package config

func sharedLabels(d Entry, o Override) Entry {
	if d.URL == o.Group {
		return d
	}
	d.Group = o.Group
	d.Description = o.Description
	d.Tags = o.Tags
	return d
}

func (f *File) applyShared(d Entry) Entry {
	for _, l := range f.Layers {
		for _, o := range l.File.Overrides {
			d = sharedLabels(d, o)
			d.Name = o.Rename
		}
	}
	return d
}
