package config

import "testing"

// FuzzParseNeverPanicsAndAcceptsOnlyValidFiles holds that the loader handles any bytes without a panic, and that a file
// it accepts also passes the schema check on its own.
func FuzzParseNeverPanicsAndAcceptsOnlyValidFiles(f *testing.F) {
	for _, s := range []string{
		`{}`, `{"$schema":"x","entries":[{"name":"a","kind":"url","url":"http://127.0.0.1"}]}`,
		`{"settings":{"mouse":"hover","motion":false}}`, `{"entries":[{"name":"a","url":"http://u@h/"}]}`, `[`, ``, "\x00",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		file, err := Store{Insecure: true}.parse(data)
		if err != nil {
			return
		}
		if file == nil {
			t.Fatal("no file and no error")
		}
		if err := Validate(data); err != nil {
			t.Fatalf("accepted bytes the schema refuses: %v", err)
		}
	})
}
