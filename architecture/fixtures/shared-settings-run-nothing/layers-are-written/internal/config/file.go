package config

type File struct {
	Shared []string `json:"shared,omitempty"`
	Layers []Layer  `json:"layers"`
}
