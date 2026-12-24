package shared

type Override struct {
	Name        string
	Rename      string
	Group       string
	Description string
	Hide        *bool
	Tags        []string
}

type Group struct {
	Name    string
	Entries []string
}

type File struct {
	Overrides []Override
	Groups    []Group
}

type problems struct {
	seen map[string]bool
}
