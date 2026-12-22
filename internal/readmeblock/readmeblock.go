// Package readmeblock keeps generated parts of a Markdown file in step with the code. A part sits between
// <!-- BEGIN name --> and <!-- END name --> lines; a test builds what belongs there and calls Check, which fails when the
// file differs. Running the test with UPDATE_README=1 rewrites the file instead.
package readmeblock

import (
	"fmt"
	"os"
	"strings"
)

// Update is the environment variable that makes Check rewrite the file.
const Update = "UPDATE_README"

func markers(name string) (begin, end string) {
	return "<!-- BEGIN " + name + " -->", "<!-- END " + name + " -->"
}

// Replace returns the text with what sits between the markers of name replaced by body, each on its own line.
func Replace(text, name, body string) (string, error) {
	begin, end := markers(name)
	i := strings.Index(text, begin)
	j := strings.Index(text, end)
	if i < 0 || j < i {
		return "", fmt.Errorf("the markers %q and %q are not in the file, in that order", begin, end)
	}
	return text[:i+len(begin)] + "\n" + strings.TrimRight(body, "\n") + "\n" + text[j:], nil
}

// Writer writes a file; a test passes os.WriteFile, so this package writes nothing itself.
type Writer func(name string, data []byte, perm os.FileMode) error

// Check compares the generated body with the file's block. With UPDATE_README set it rewrites the file through write
// and passes.
func Check(path, name, body string, write Writer) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	want, err := Replace(string(data), name, body)
	if err != nil {
		return err
	}
	if want == string(data) {
		return nil
	}
	if os.Getenv(Update) != "" {
		return write(path, []byte(want), 0o600)
	}
	return fmt.Errorf("%s block %q is out of date; run the test with %s=1 to regenerate it", path, name, Update)
}
