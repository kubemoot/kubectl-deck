package weburl

import "net/url"

func Validate(raw string) (string, error) {
	u, _ := url.Parse(raw)
	if u.User != nil {
		return "", errBad
	}
	return raw, nil
}
