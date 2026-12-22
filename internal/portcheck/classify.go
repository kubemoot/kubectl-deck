package portcheck

import (
	"bytes"
	"fmt"
	"mime"
	"strings"
	"unicode"
	"unicode/utf8"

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
	protoHTTP2   = "HTTP/2"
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
	{protoHTTP2, isHTTP2Settings},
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

// textLine is the first line of what a server sent, cleaned and cut short, and whether the bytes are printable text. A
// binary greeting is never shown, not even in part.
func textLine(b []byte) (string, bool) {
	line := firstLineBytes(b)
	if len(line) > maxGreeting {
		line = line[:maxGreeting]
	}
	if len(line) == 0 || !printable(line) {
		return "", false
	}
	text := sanitize.Line(string(line))
	if text == "" {
		return "", false
	}
	if r := []rune(text); len(r) > maxShown {
		text = string(r[:maxShown]) + "..."
	}
	return text, true
}

// printable says whether the bytes are UTF-8 text with no control character but the tab. A rune cut off at the end is
// not held against it.
func printable(b []byte) bool {
	for i := 0; i < len(b); {
		if !utf8.FullRune(b[i:]) {
			return true // a rune cut off at the end
		}
		r, size := utf8.DecodeRune(b[i:])
		if r == utf8.RuneError && size == 1 {
			return false
		}
		if unicode.IsControl(r) && r != '\t' {
			return false
		}
		i += size
	}
	return true
}

// describeFirst says what a server sent first: its first line, quoted, or how many bytes of binary data.
func describeFirst(b []byte) string {
	if text, ok := textLine(b); ok {
		return fmt.Sprintf("%q", text)
	}
	return fmt.Sprintf("%d bytes of binary data first", len(b))
}

// displayNames are the names a person knows a declared protocol by.
var displayNames = map[string]string{
	"postgres": "PostgreSQL", "postgresql": "PostgreSQL", "mysql": "MySQL", "mariadb": "MariaDB", "redis": "Redis",
	"mongo": "MongoDB", "mongodb": "MongoDB", "nats": "NATS", "kafka": "Kafka", "amqp": "AMQP", "rabbitmq": "RabbitMQ",
	"memcached": "Memcached", "grpc": "gRPC", "ssh": "SSH", "smtp": "SMTP", "ldap": "LDAP", "etcd": "etcd",
}

// displayName is the usual way to write a declared protocol, or the name as declared, cleaned.
func displayName(declared string) string {
	if n, ok := displayNames[strings.ToLower(declared)]; ok {
		return n
	}
	return sanitize.Line(declared)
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
