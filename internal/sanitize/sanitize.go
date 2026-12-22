// Package sanitize is the one gate every string from the cluster or a settings file passes
// before it reaches a terminal. A terminal reads escape sequences in text (OSC 52 writes the
// clipboard, others redraw the screen or hide text), and bidirectional controls reorder text so a
// name reads as something else. Clean drops those characters; nothing is kept that a terminal could
// act on.
package sanitize

import (
	"bytes"
	"io"
	"strings"
	"sync"
	"unicode/utf8"
)

const (
	del        = 0x7f
	c1Start    = 0x80
	c1End      = 0x9f
	replaceRun = utf8.RuneError
)

// span is an inclusive range of runes.
type span struct{ lo, hi rune }

// droppedSpans lists what must not reach a terminal: the C0 controls (tab, newline and carriage
// return among them), DEL, the C1 controls, the zero-width characters, direction marks and joiners,
// the line and paragraph separators, the bidirectional embeddings, overrides and isolates, the
// invisible operators, the Arabic letter mark, the grapheme joiner, the byte order mark, the soft hyphen, the Hangul
// and Mongolian fillers that draw as blanks, the interlinear annotation marks, and the tag characters.
var droppedSpans = []span{
	{0x00, 0x1f}, {del, del}, {c1Start, c1End},
	{0x00ad, 0x00ad}, {0x034f, 0x034f}, {0x061c, 0x061c}, {0x115f, 0x1160}, {0x180e, 0x180e},
	{0x200b, 0x200f}, {0x2028, 0x2029}, {0x202a, 0x202e},
	{0x2060, 0x2064}, {0x2066, 0x2069}, {0x3164, 0x3164}, {0xfeff, 0xfeff}, {0xfff9, 0xfffb}, {0xe0000, 0xe007f},
}

func dropped(r rune) bool {
	for _, s := range droppedSpans {
		if r >= s.lo && r <= s.hi {
			return true
		}
	}
	return false
}

// bad reports a rune that is dropped, or U+FFFD, whether it stands for an invalid byte or was written out.
func bad(r rune) bool { return r == replaceRun || dropped(r) }

// Clean returns s without any character a terminal could act on. A byte that is not valid UTF-8 is
// dropped too, and so is U+FFFD written out, the mark of text that was already broken. The result is safe to print on one
// line.
func Clean(s string) string {
	if isClean(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if !bad(r) {
			b.WriteRune(r)
		}
		i += size
	}
	return b.String()
}

// Line is Clean for text that must stay on one line: every run of white space, a line break or a tab included, becomes
// one space, so a value from the cluster cannot start a new row of a table or a screen.
func Line(s string) string { return Clean(strings.Join(strings.Fields(s), " ")) }

func isClean(s string) bool {
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if bad(r) {
			return false
		}
		i += size
	}
	return true
}

// All cleans each string in place and returns the slice.
func All(in []string) []string {
	for i, s := range in {
		in[i] = Clean(s)
	}
	return in
}

// Writer wraps w so that everything written through it is clean, except the newline and the
// tab, which deck's own formatting uses. It is placed on the command's output and error streams, so
// a message that quotes a cluster string cannot carry an escape sequence to the terminal. A character
// split across two writes is held until its remaining bytes arrive, so it is judged whole.
type Writer struct {
	mu      sync.Mutex
	w       io.Writer
	pending []byte
}

// NewWriter returns a Writer that sanitizes everything written to w.
func NewWriter(w io.Writer) *Writer { return &Writer{w: w} }

// Write drops the dangerous characters of p, then writes the rest. It reports len(p) on success,
// so callers do not see a short write for dropped bytes.
func (s *Writer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data := append(s.pending, p...)
	s.pending = nil
	if keep := incompleteTail(data); keep > 0 {
		s.pending = append([]byte(nil), data[len(data)-keep:]...)
		data = data[:len(data)-keep]
	}
	if _, err := s.w.Write(cleanBytes(data)); err != nil {
		return 0, err
	}
	return len(p), nil
}

// incompleteTail is the length of a trailing partial UTF-8 character: the start of a multi-byte character whose
// remaining bytes have not arrived yet.
func incompleteTail(p []byte) int {
	for n := 1; n < utf8.UTFMax && n <= len(p); n++ {
		tail := p[len(p)-n:]
		if utf8.RuneStart(tail[0]) {
			if !utf8.FullRune(tail) {
				return n
			}
			return 0
		}
	}
	return 0
}
func cleanBytes(p []byte) []byte {
	var out bytes.Buffer
	out.Grow(len(p))
	for i := 0; i < len(p); {
		r, size := utf8.DecodeRune(p[i:])
		keep := r == '\n' || r == '\t' || !bad(r)
		if keep {
			out.Write(p[i : i+size])
		}
		i += size
	}
	return out.Bytes()
}

// Link makes a terminal hyperlink (OSC 8) of text that opens address. It is the one escape sequence deck writes on
// purpose, so it is built here and checked: the address must be a plain printable ASCII http or https address with no
// escape, control or space character in it (anything else gives the cleaned text alone), and the text is cleaned, so
// neither can end the sequence early or start another one.
func Link(text, address string) string {
	text = Clean(text)
	if !safeAddress(address) {
		return text
	}
	return "\x1b]8;;" + address + "\x1b\\" + text + "\x1b]8;;\x1b\\"
}

func safeAddress(a string) bool {
	if !strings.HasPrefix(a, "http://") && !strings.HasPrefix(a, "https://") {
		return false
	}
	return strings.IndexFunc(a, func(r rune) bool { return r <= ' ' || r >= 0x7f || r == '\\' }) < 0
}

// WriteLink writes the text as a hyperlink to the address, on the underlying stream and past the filter that removes
// every other escape sequence, because Link built it and checked both parts.
func (s *Writer) WriteLink(text, address string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := io.WriteString(s.w, Link(text, address))
	return err
}
