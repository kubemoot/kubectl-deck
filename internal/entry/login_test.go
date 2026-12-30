package entry

import "testing"

func TestValidLogin(t *testing.T) {
	for _, v := range Logins {
		if !ValidLogin(v) {
			t.Fatalf("%q refused", v)
		}
	}
	if ValidLogin("Header") || ValidLogin("basic") {
		t.Fatal("an unknown login accepted")
	}
}

func TestHeaderLoginNeedsTheSettingAndACredential(t *testing.T) {
	cred := &Credential{Source: CredToken}
	for name, tc := range map[string]struct {
		e    Entry
		want bool
	}{
		"header with a credential":    {Entry{Login: LoginHeader, Credential: cred}, true},
		"default with a credential":   {Entry{Credential: cred}, false},
		"clipboard with a credential": {Entry{Login: LoginClipboard, Credential: cred}, false},
		"header with no credential":   {Entry{Login: LoginHeader}, false},
		"header with none":            {Entry{Login: LoginHeader, Credential: &Credential{Source: CredNone}}, false},
		"header with an empty source": {Entry{Login: LoginHeader, Credential: &Credential{}}, false},
	} {
		if got := tc.e.HeaderLogin(); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
