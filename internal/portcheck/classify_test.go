package portcheck

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestClassifyContentType(t *testing.T) {
	cases := map[string]contentClass{
		"text/html": classPage, "TEXT/HTML; charset=UTF-8": classPage, "application/xhtml+xml": classPage,
		"text/plain": classText, "text/event-stream": classText, "application/json": classText, "application/xml": classText,
		"image/svg+xml": classText, "application/problem+json": classText, "text/xml": classText,
		"application/octet-stream": classOther, "image/png": classOther, "application/grpc": classOther,
		"application/json5": classOther, "": classOther, ";;;": classOther,
	}
	for ct, want := range cases {
		if _, got := classifyContentType(ct); got != want {
			t.Errorf("%q: got %d, want %d", ct, got, want)
		}
	}
}

func TestClassifyBannerAndReply(t *testing.T) {
	banners := map[string]string{
		"SSH-2.0-x\r\n": protoSSH, "220 a ESMTP\r\n": protoSMTP, "220 ftpd FTP ready": protoFTP, "220 x": protoSMTPFTP,
		"+OK POP3 ready": protoPOP3, "* OK IMAP4": protoIMAP, "RFB 003.008\n": protoVNC, "hello": "", "": "",
	}
	for in, want := range banners {
		if got := classifyBanner([]byte(in)); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	if classifyBanner([]byte{0x4a, 0, 0, 0, 0x0a, '8', '.', '0'}) != protoMySQL {
		t.Error("a MySQL handshake")
	}
	replies := map[string]replyKind{
		"\x00\x00\x12\x04\x00\x00\x00\x00\x00": replyHTTP2, "\x15\x03\x01\x00\x02\x02\x46": replyTLSAlert,
		"-ERR x": replyRedis, "-DENIED x": replyRedis, "junk": replyUnknown, "": replyUnknown,
	}
	for in, want := range replies {
		if got := classifyReply([]byte(in)); got != want {
			t.Errorf("%q: %d", in, got)
		}
	}
}

func TestTextLineShowsOnlyPrintableText(t *testing.T) {
	cases := map[string]string{"SSH-2.0-x\r\nrest": "SSH-2.0-x", "caf\u00e9 ready": "caf\u00e9 ready", "tab\there": "tab here"}
	for in, want := range cases {
		if got, ok := textLine([]byte(in)); !ok || got != want {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "\x00\x01\x02", "a\x1b[31mb", "\xff\xfe", "@\x00\x00\x12\x04", "\r\nrest"} {
		if got, ok := textLine([]byte(in)); ok {
			t.Errorf("%q is not text, but showed as %q", in, got)
		}
	}
	long, ok := textLine([]byte(strings.Repeat("x", 1000)))
	if !ok || utf8.RuneCountInString(long) != maxShown+3 || !strings.HasSuffix(long, "...") {
		t.Errorf("%q", long)
	}
}

func TestDescribeFirstNeverShowsBinary(t *testing.T) {
	if got := describeFirst([]byte("hello\r\n")); got != `"hello"` {
		t.Error(got)
	}
	if got := describeFirst([]byte{0, 0, 0x12, 4, 0, 0, 0, 0, 0}); got != "9 bytes of binary data first" {
		t.Error(got)
	}
}

func TestAnHTTP2SettingsFrameIsRecognizedWhenTheServerSpeaksFirst(t *testing.T) {
	// A gRPC server (hubble-relay, h2c) sends SETTINGS before any request: length 18, type 4, flags 0, stream 0.
	frame := append([]byte{0, 0, 0x12, 0x04, 0, 0, 0, 0, 0}, make([]byte, 18)...)
	if classifyBanner(frame) != protoHTTP2 {
		t.Fatal("a SETTINGS frame on stream 0 is HTTP/2")
	}
	for name, b := range map[string][]byte{
		"a data frame":      {0, 0, 1, 0x00, 0, 0, 0, 0, 0, 'x'},
		"a stream not zero": {0, 0, 0, 0x04, 0, 0, 0, 0, 1},
		"too short":         {0, 0, 0, 0x04},
	} {
		if classifyBanner(b) == protoHTTP2 {
			t.Errorf("%s is not a SETTINGS frame", name)
		}
	}
}

func TestDisplayNameUsesTheUsualSpellingOrTheCleanedName(t *testing.T) {
	if displayName("postgresql") != "PostgreSQL" || displayName("NATS") != "NATS" || displayName("odd\x1bname") != "oddname" {
		t.Fatal(displayName("postgresql"), displayName("NATS"), displayName("odd\x1bname"))
	}
}

// FuzzClassifyAServersFirstBytes holds that whatever a server sends, the classifiers do not panic and what deck would
// print is one short line with no control character.
func FuzzClassifyAServersFirstBytes(f *testing.F) {
	for _, s := range []string{"SSH-2.0-x\r\n", "220 mail ESMTP", "\x4a\x00\x00\x00\x0a8.0", "\x00\x00\x00\x04\x00\x00\x00\x00\x00", "\x15\x03\x01", "-ERR", "\x1b[2J\x07", "\xff\xfe", ""} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		_ = classifyBanner(b)
		_ = classifyReply(b)
		line, _ := textLine(b)
		if strings.ContainsAny(line, "\x1b\x07\r\n\x00") || utf8.RuneCountInString(line) > maxShown+3 || !utf8.ValidString(line) {
			t.Fatalf("%q shows as %q", b, line)
		}
		if got := bannerLine(b, 0, ""); strings.ContainsAny(got, "\x1b\x07\r\n") {
			t.Fatalf("%q: %q", b, got)
		}
	})
}
