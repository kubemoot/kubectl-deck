package weburl

import "strings"

func Validate(raw string) (string, error) {
	u, _ := url.Parse(raw)
	if strings.Contains(u.Host, "@") {
		return "", errBad
	}
	return raw, nil
}
