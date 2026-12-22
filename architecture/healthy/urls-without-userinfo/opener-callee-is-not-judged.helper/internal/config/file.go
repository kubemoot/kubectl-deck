package config

import "github.com/kubemoot/kubectl-deck/internal/weburl"

func singleEntryProblems(u string) error {
	_, err := weburl.Validate(u)
	return err
}

func overrideFieldProblems(u string) error {
	_, err := weburl.Validate(u)
	return err
}

func applyLinkFields(u string) string {
	v, _ := weburl.Validate(u)
	return v
}
