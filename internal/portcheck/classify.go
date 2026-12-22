package portcheck

import (
	"bytes"
	"mime"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// The most of a server's first reply deck keeps and shows.
const (
	maxGreeting = 256
	maxShown    = 60
)

const (
	textHTML     = "text/html"
	textXHTML    = "application/xhtml+xml"
	protoSSH     = "SSH"
	protoSMTP    = "SMTP"
	protoFTP     = "FTP"
	protoMySQL   = "MySQL"
	protoRedis   = "Redis"
	protoPOP3    = "POP3"
	protoIMAP    = "IMAP"
	protoVNC     = "VNC"
	protoSMTPFTP = "SMTP or FTP"
)

// contentClass says what a response's content type means for opening it in a browser.
type contentClass int

const (
	classPage  contentClass = iota // a web page: open
	classText                      // text a browser shows, but not a page: open and say so
	classOther                     // anything else: do not open
)

// classifyContentType sorts a Content-Type header value. The media type is read without its parameters and without
// regard to case; a value that does not parse is classOther.
func classifyContentType(value string) (media string, class contentClass) {
	media, _, err := mime.ParseMediaType(value)
	if err != nil {
		return sanitize.Line(value), classOther
	}
	switch {
	case media == textHTML || media == textXHTML:
		return media, classPage
	case strings.HasPrefix(media, "text/"), strings.HasSuffix(media, "/xml"), strings.HasSuffix(media, "+xml"),
		strings.HasSuffix(media, "+json"), media == "application/json":
		return media, classText
	}
	return media, classOther
}

// banner is a server-first protocol deck knows by the first bytes the server sends.
type banner struct {
	name  string
	match func(b []byte) bool
}

func hasPrefix(prefix string) func([]byte) bool {
	return func(b []byte) bool { return bytes.HasPrefix(b, []byte(prefix)) }
}

func code220(word string) func([]byte) bool {
	return func(b []byte) bool {
		return bytes.HasPrefix(b, []byte("220")) && bytes.Contains(bytes.ToUpper(firstLineBytes(b)), []byte(word))
	}
}

// mysqlGreeting is a MySQL or MariaDB handshake: a 3 byte length, sequence number 0, then protocol version 10.
func mysqlGreeting(b []byte) bool {
	const protocolVersion = 0x0a
	return len(b) > 5 && b[3] == 0 && b[4] == protocolVersion && b[0] > 0
}

// banners are tried in order; the first match names the protocol.
var banners = []banner{
	{protoSSH, hasPrefix("SSH-")},
	{protoMySQL, mysqlGreeting},
	{protoSMTP, code220("SMTP")},
	{protoFTP, code220("FTP")},
	{protoSMTPFTP, hasPrefix("220")},
	{protoPOP3, hasPrefix("+OK")},
	{protoIMAP, hasPrefix("* OK")},
	{protoVNC, hasPrefix("RFB ")},
}

// classifyBanner names the protocol of a server's first bytes, or "" when it is not one deck knows.
func classifyBanner(b []byte) string {
	for _, k := range banners {
		if k.match(b) {
			return k.name
		}
	}
	return ""
}

func firstLineBytes(b []byte) []byte {
	if i := bytes.IndexAny(b, "\r\n"); i >= 0 {
		return b[:i]
	}
	return b
}

// shownLine is the first line of what a server sent, cleaned and cut short, safe to print. Bytes that clean away
// entirely (a binary greeting) are said in words.
func shownLine(b []byte) string {
	if len(b) > maxGreeting {
		b = b[:maxGreeting]
	}
	line := sanitize.Line(string(firstLineBytes(b)))
	if line == "" {
		return "binary data"
	}
	if r := []rune(line); len(r) > maxShown {
		line = string(r[:maxShown]) + "..."
	}
	return line
}

// replyKind is what the first bytes of a reply to an HTTP request are, when they are not HTTP.
type replyKind int

const (
	replyUnknown replyKind = iota
	replyHTTP2
	replyTLSAlert
	replyRedis
)

// isHTTP2Settings says whether the bytes start with an HTTP/2 SETTINGS frame: a 9 byte header with type 4 on stream 0.
func isHTTP2Settings(b []byte) bool {
	const (
		frameHeader   = 9
		settingsFrame = 0x04
	)
	return len(b) >= frameHeader && b[3] == settingsFrame && bytes.Equal(b[5:frameHeader], []byte{0, 0, 0, 0})
}

// isTLSAlert says whether the bytes start with a TLS alert record.
func isTLSAlert(b []byte) bool {
	const (
		alertRecord = 0x15
		tlsMajor    = 0x03
	)
	return len(b) >= 2 && b[0] == alertRecord && b[1] == tlsMajor
}

// classifyReply tells what answered an HTTP/1.1 request with something that is not an HTTP/1.1 response.
func classifyReply(b []byte) replyKind {
	switch {
	case isHTTP2Settings(b):
		return replyHTTP2
	case isTLSAlert(b):
		return replyTLSAlert
	case bytes.HasPrefix(b, []byte("-ERR")), bytes.HasPrefix(b, []byte("-DENIED")):
		return replyRedis
	}
	return replyUnknown
}
