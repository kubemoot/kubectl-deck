package sanitize

import (
	"bytes"
	"strings"
	"testing"
)

func TestCleanDropsEachCharacterClass(t *testing.T) {
	cases := map[string]string{
		"c0 escape":             "a\x1b[31mred\x1b[0m",
		"osc 52 clipboard":      "x\x1b]52;c;ZXZpbA==\x07y",
		"nul":                   "a\x00b",
		"newline and tab":       "a\nb\tc\r",
		"del":                   "a\x7fb",
		"c1 csi":                "a\u009bb",
		"c1 nel":                "a\u0085b",
		"bidi embedding":        "a\u202ab",
		"bidi override":         "a\u202eb",
		"bidi isolate":          "a\u2066b\u2069c",
		"zero width joiner":     "a\u200db",
		"zero width space":      "a\u200bb",
		"word joiner":           "a\u2060b",
		"bom":                   "a\ufeffb",
		"line separator":        "a\u2028b",
		"arabic letter mark":    "a\u061cb",
		"soft hyphen":           "a\u00adb",
		"hangul choseong fill":  "a\u115fb",
		"hangul jungseong":      "a\u1160b",
		"mongolian vowel sep":   "a\u180eb",
		"hangul filler":         "a\u3164b",
		"annotation anchor":     "a\ufff9b",
		"annotation separator":  "a\ufffab",
		"annotation terminator": "a\ufffbb",
		"tag space":             "a\U000e0020b",
		"tag begin":             "a\U000e0001b",
		"tag end of range":      "a\U000e007fb",
		"invalid utf8 byte":     "a\xffb",
		"truncated multi-byte":  "a\xe2\x80",
	}
	for name, in := range cases {
		got := Clean(in)
		if strings.ContainsAny(got, "\x1b\x00\x07\n\t\r\x7f") {
			t.Errorf("%s: control survived: %q", name, got)
		}
		for _, r := range got {
			if dropped(r) || r == 0xfffd {
				t.Errorf("%s: %U survived in %q", name, r, got)
			}
		}
	}
}

func TestCleanKeepsOrdinaryText(t *testing.T) {
	for _, in := range []string{"", "grafana", "Grafana (prod) - metrics", "café", "日本語", "emoji \U0001f600", "a b"} {
		if got := Clean(in); got != in {
			t.Errorf("Clean(%q) = %q, want unchanged", in, got)
		}
	}
}

func TestCleanLeavesTheEscapeBodyAsHarmlessText(t *testing.T) {
	got := Clean("\x1b[2Jboom")
	if strings.Contains(got, "\x1b") {
		t.Fatalf("escape survived: %q", got)
	}
}

func TestAllCleansInPlace(t *testing.T) {
	in := []string{"a\x1bb", "ok"}
	out := All(in)
	if out[0] != "ab" || out[1] != "ok" {
		t.Fatalf("got %q", out)
	}
}

func TestWriterKeepsNewlineAndTabButNothingElse(t *testing.T) {
	var buf bytes.Buffer
	w := NewWriter(&buf)
	n, err := w.Write([]byte("name\tvalue\n\x1b]52;c;QQ==\x07evil\u202e\n"))
	if err != nil {
		t.Fatal(err)
	}
	if n != len("name\tvalue\n\x1b]52;c;QQ==\x07evil\u202e\n") {
		t.Fatalf("short write reported: %d", n)
	}
	if got, want := buf.String(), "name\tvalue\n]52;c;QQ==evil\n"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, bytes.ErrTooLarge }

func TestWriterReportsTheUnderlyingError(t *testing.T) {
	if _, err := NewWriter(failWriter{}).Write([]byte("x")); err == nil {
		t.Fatal("want the underlying error")
	}
}

func FuzzCleanNeverLeavesAControl(f *testing.F) {
	f.Add("a\x1bb")
	f.Add("\u202e")
	f.Fuzz(func(t *testing.T, s string) {
		for _, r := range Clean(s) {
			if dropped(r) || r == 0xfffd {
				t.Fatalf("%U survived", r)
			}
		}
	})
}

func TestEveryNewlyDroppedCharacterIsRemovedExactly(t *testing.T) {
	for _, r := range []rune{0x00ad, 0x115f, 0x1160, 0x180e, 0x3164, 0xfff9, 0xfffa, 0xfffb, 0xe0000, 0xe0041, 0xe007f} {
		if got := Clean("a" + string(r) + "b"); got != "ab" {
			t.Errorf("%U: got %q", r, got)
		}
	}
	for _, r := range []rune{0x00ac, 0x00ae, 0x115e, 0x1161, 0x180d, 0x180f, 0x3163, 0x3165, 0xfff8, 0xfffc, 0xdffff, 0xe0080} {
		if got := Clean("a" + string(r) + "b"); got != "a"+string(r)+"b" {
			t.Errorf("%U is ordinary text and must stay: %q", r, got)
		}
	}
}

// splits writes data in two parts at every byte position and returns what reached the underlying writer.
func splits(t *testing.T, data string, at int) string {
	t.Helper()
	var buf bytes.Buffer
	w := NewWriter(&buf)
	for _, part := range []string{data[:at], data[at:]} {
		n, err := w.Write([]byte(part))
		if err != nil || n != len(part) {
			t.Fatalf("write %q: %d %v", part, n, err)
		}
	}
	return buf.String()
}

func TestWriterJudgesACharacterSplitAcrossWrites(t *testing.T) {
	for _, in := range []string{"a\u202eb", "a\u00adb", "a\U000e0041b", "a\u2028b"} {
		for at := 0; at <= len(in); at++ {
			if got := splits(t, in, at); got != "ab" {
				t.Errorf("%q split at %d: got %q", in, at, got)
			}
		}
	}
	for at := 0; at <= len("a\u00e9\u4e2d\U0001f600b"); at++ {
		if got := splits(t, "a\u00e9\u4e2d\U0001f600b", at); got != "a\u00e9\u4e2d\U0001f600b" {
			t.Errorf("a kept character split at %d came out as %q", at, got)
		}
	}
}

func TestWriterHoldsAPartialCharacterUntilItsRestArrives(t *testing.T) {
	var buf bytes.Buffer
	w := NewWriter(&buf)
	_, _ = w.Write([]byte("x\xe2\x80"))
	if buf.String() != "x" {
		t.Fatalf("the partial character must be held: %q", buf.String())
	}
	_, _ = w.Write([]byte("\xaey"))
	if buf.String() != "xy" {
		t.Fatalf("got %q", buf.String())
	}
}

func TestLinkIsOneSequenceAndRefusesAnAddressThatCouldEndItEarly(t *testing.T) {
	if got := Link("here", "https://a.example/x"); got != "\x1b]8;;https://a.example/x\x1b\\here\x1b]8;;\x1b\\" {
		t.Fatalf("%q", got)
	}
	for _, bad := range []string{"https://a.example/\x07x", "https://a.example/\x1b\\x", "https://a.example/ x", "file:///etc/passwd", "javascript:1", "https://a.example/\u202e", ""} {
		if got := Link("t", bad); strings.ContainsRune(got, 0x1b) {
			t.Errorf("%q gave a link: %q", bad, got)
		}
	}
	if got := Link("a\x1b]8;;evil\x07b", "https://a.example"); strings.Count(got, "\x1b") != 4 {
		t.Fatalf("the text must not add a sequence: %q", got)
	}
}
