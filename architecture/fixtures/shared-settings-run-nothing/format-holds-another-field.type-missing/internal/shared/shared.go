package shared

type Override struct {
	Name        string
	Rename      string
	Group       string
	Description string
	Hide        *bool
	Tags        []string
}

type Order struct {
	Name    string
	Entries []string
}

type File struct {
	Overrides []Override
	Groups    []Group
}
