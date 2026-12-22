package pagecheck

import "github.com/kubemoot/kubectl-deck/internal/weburl"

func webAddress(a string) bool {
	_, err := weburl.Validate(a)
	return err == nil
}

func loopbackURL(a string) bool {
	_, err := weburl.Validate(a)
	return err == nil
}
