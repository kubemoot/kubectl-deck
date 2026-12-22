package settings

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// The Edit as JSON category shows the whole settings file as text. The text is checked on input and on Save: first the
// JSON syntax, then the schema and deck's own rules, each problem in words and with its line. Save goes through the
// same confirmation as the forms (a command or a credential still needs the terminal's answer) and is refused when
// the file changed on disk since the page was drawn.

// jsonProblem is one thing wrong with the text, with its 1-based line (0 when it belongs to no line).
type jsonProblem struct {
	Line, Col int
	Text      string
}

// jsonFragment is what the editor's templates are drawn from.
type jsonFragment struct {
	J    *jsonView
	CSRF string
}

func jsonData(v *jsonView, csrf string) jsonFragment { return jsonFragment{v, csrf} }

// viewOf is the editor for the text, checked, tied to the fingerprint of the file version it was made against.
func viewOf(text, fp string) *jsonView {
	v := &jsonView{Text: text, Fingerprint: fp, Problems: checkJSON([]byte(text))}
	v.Summary = summarize(v.Problems)
	return v
}

// jsonView is what the editor shows.
type jsonView struct {
	Text, Fingerprint string
	Problems          []jsonProblem
	// Summary is the sentence the live region announces after a check.
	Summary string
}

const textUnreadable = "the text could not be read"

const (
	catJSON      = "json"
	maxJSONDepth = 100
	emptyFile    = "the file is empty; write {} for no settings"
)

// fingerprintHex is the fingerprint of the file's bytes as the page carries it.
func fingerprintHex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// rawFile reads the settings file as it is, even when it does not pass validation, so a broken file can be repaired
// here. A missing file reads as an empty settings.
func (s *Server) rawFile() []byte {
	data, err := os.ReadFile(s.opts.Store.Path)
	if err != nil {
		return nil
	}
	return data
}

// newJSONView builds the editor for the text: the file's own bytes, or the text the person typed.
func (s *Server) newJSONView(sel selection) *jsonView {
	disk := s.rawFile()
	text := string(disk)
	if sel.hasText {
		text = sel.text
	} else if len(disk) == 0 {
		text = "{}\n"
	}
	fp := fingerprintHex(disk)
	if sel.hasText {
		fp = sel.fp // kept text stays tied to the version of the file it was made against
	}
	return viewOf(text, fp)
}

func summarize(ps []jsonProblem) string {
	switch len(ps) {
	case 0:
		return "No problems found."
	case 1:
		return "1 problem: " + describeProblem(ps[0])
	default:
		return fmt.Sprintf("%d problems, the first: %s", len(ps), describeProblem(ps[0]))
	}
}

func describeProblem(p jsonProblem) string { return p.Label() }

// Label is the problem as the page and the live region say it: "line 12, column 5: missing comma".
func (p jsonProblem) Label() string {
	switch {
	case p.Line == 0:
		return p.Text
	case p.Col == 0:
		return fmt.Sprintf("line %d: %s", p.Line, p.Text)
	}
	return fmt.Sprintf("line %d, column %d: %s", p.Line, p.Col, p.Text)
}

// checkJSON is every problem of the text, in the order of the file. A syntax error is reported alone, because nothing
// else can be read until it is fixed.
func checkJSON(data []byte) []jsonProblem {
	if len(bytes.TrimSpace(data)) == 0 {
		return []jsonProblem{{Text: emptyFile}}
	}
	var doc interface{}
	if err := json.Unmarshal(data, &doc); err != nil {
		return []jsonProblem{syntaxProblem(data, err)}
	}
	err := config.Validate(data)
	if err == nil {
		return nil
	}
	at := locate(data)
	var out []jsonProblem
	for _, p := range problemsOf(err) {
		out = append(out, jsonProblem{Line: lineOf(data, at, p.path), Text: sanitize.Clean(p.text)})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Line < out[j].Line })
	return slices.CompactFunc(out, func(a, b jsonProblem) bool { return a == b })
}

// pathProblem is a problem at a JSON path, in words.
type pathProblem struct{ path, text string }

// problemsOf says each problem of a validation error in words. The sentences deck wrote for a person pass as they are;
// the schema's own lines are never shown, and become the words the forms use.
func problemsOf(err error) []pathProblem {
	var se *config.SchemaError
	if !errors.As(err, &se) {
		var out []pathProblem
		for _, line := range strings.Split(err.Error(), "\n") {
			path, msg, ok := strings.Cut(strings.TrimSpace(line), ": ")
			if !ok || !strings.HasPrefix(path, "/") {
				path, msg = "", strings.TrimSpace(line)
			}
			if msg != "" {
				out = append(out, pathProblem{path, msg})
			}
		}
		return out
	}
	var out []pathProblem
	for _, line := range se.Plain {
		path, msg, _ := strings.Cut(line, ": ")
		out = append(out, pathProblem{path, msg})
	}
	for _, line := range se.Detail {
		out = append(out, detailProblems(line)...)
	}
	return out
}

// detailProblems turns one schema line into words.
func detailProblems(line string) []pathProblem {
	path, msg, _ := strings.Cut(strings.TrimSpace(line), ": ")
	path = strings.TrimRight(path, "/") // the document itself is "/" in the schema's lines
	field, _ := splitLine(line)
	switch {
	case strings.Contains(msg, "'not' failed"):
		return nil // said in words by the plain sentences
	case strings.Contains(msg, "missing propert"):
		var out []pathProblem
		for _, m := range quotedName.FindAllStringSubmatch(msg, -1) {
			out = append(out, pathProblem{path, fmt.Sprintf("%q is missing: %s", m[1], plainFor(m[1]))})
		}
		return out
	case strings.Contains(msg, "additional propert"):
		var out []pathProblem
		for _, m := range quotedName.FindAllStringSubmatch(msg, -1) {
			out = append(out, pathProblem{path + "/" + m[1], fmt.Sprintf("%q is not a setting deck knows", m[1])})
		}
		return out
	}
	return []pathProblem{{path, fmt.Sprintf("%q: %s", field, plainFor(field))}}
}

// syntaxProblem says where and what the JSON syntax error is, in words: "line 12, column 5: missing comma".
func syntaxProblem(data []byte, err error) jsonProblem {
	var se *json.SyntaxError
	if !errors.As(err, &se) {
		return jsonProblem{Text: "this is not valid JSON"}
	}
	off := min(max(int(se.Offset)-1, 0), len(data))
	line := 1 + bytes.Count(data[:off], []byte("\n"))
	start := bytes.LastIndexByte(data[:off], '\n') + 1
	col := utf8.RuneCount(data[start:off]) + 1
	return jsonProblem{Line: line, Col: col, Text: syntaxWords(se.Error())}
}

// syntaxWords maps the decoder's message to words for a person.
func syntaxWords(msg string) string {
	for _, m := range []struct{ has, words string }{
		{"unexpected end of JSON input", "the file ends too early: a bracket or a quote is not closed"},
		{"after object key:value pair", "missing comma"},
		{"after array element", "missing comma"},
		{"after object key", "missing colon after the name"},
		{"after top-level value", "extra text after the end of the settings"},
		{"looking for beginning of object key string", "a name in double quotes is expected here (a comma before a closing brace?)"},
		{"looking for beginning of value", "a value is expected here: text in double quotes, a number, true, false, null, a list or an object"},
		{"in string literal", "a line break or control character inside text; write \\n for a line break"},
		{"in string escape code", "a backslash in text must be followed by n, t, r, b, f, u, a quote or another backslash"},
		{"in \\u hexadecimal character escape", "\\u must be followed by four hexadecimal digits"},
		{"exceeded max depth", "the lists and objects are nested too deeply"},
		{"in literal", "this word is not true, false or null"},
		{"in numeric literal", "this is not a valid number"},
	} {
		if strings.Contains(msg, m.has) {
			return m.words
		}
	}
	return "this is not valid JSON here"
}

// locate maps every JSON path of a document to the offset where its key (or, for a list item, its value) starts.
// It reads text already known to be valid JSON, and stops at a depth no settings file has.
func locate(data []byte) map[string]int {
	l := &locator{data: data, at: map[string]int{"": 0}}
	l.value("", 0)
	return l.at
}

type locator struct {
	data []byte
	i    int
	at   map[string]int
}

func (l *locator) space() {
	for l.i < len(l.data) && bytes.IndexByte([]byte(" \t\r\n"), l.data[l.i]) >= 0 {
		l.i++
	}
}

func (l *locator) value(path string, depth int) {
	l.space()
	if depth > maxJSONDepth {
		l.i = len(l.data) // no settings file nests this deep: stop reading, so no loop waits for a token
		return
	}
	if l.i >= len(l.data) {
		return
	}
	switch l.data[l.i] {
	case '{':
		l.object(path, depth)
	case '[':
		l.list(path, depth)
	case '"':
		l.str()
	default:
		for l.i < len(l.data) && bytes.IndexByte([]byte(",}] \t\r\n"), l.data[l.i]) < 0 {
			l.i++
		}
	}
}

// str skips a string and returns its decoded text.
func (l *locator) str() string {
	start := l.i
	l.i++
	for l.i < len(l.data) && l.data[l.i] != '"' {
		if l.data[l.i] == '\\' {
			l.i++
		}
		l.i++
	}
	l.i++
	var s string
	if l.i <= len(l.data) {
		_ = json.Unmarshal(l.data[start:l.i], &s)
	}
	return s
}

func (l *locator) object(path string, depth int) {
	l.i++
	for {
		l.space()
		if l.i >= len(l.data) || l.data[l.i] == '}' {
			l.i++
			return
		}
		if l.data[l.i] == ',' {
			l.i++
			continue
		}
		keyAt := l.i
		key := l.str()
		l.space()
		l.i++ // the colon
		child := path + "/" + key
		l.at[child] = keyAt
		l.value(child, depth+1)
	}
}

func (l *locator) list(path string, depth int) {
	l.i++
	for n := 0; ; {
		l.space()
		if l.i >= len(l.data) || l.data[l.i] == ']' {
			l.i++
			return
		}
		if l.data[l.i] == ',' {
			l.i++
			continue
		}
		child := fmt.Sprintf("%s/%d", path, n)
		l.at[child] = l.i
		l.value(child, depth+1)
		n++
	}
}

// lineOf is the line of the path, or of its nearest parent that has one; 0 for no path.
func lineOf(data []byte, at map[string]int, path string) int {
	if path == "" {
		return 0
	}
	for p := path; ; {
		if off, ok := at[p]; ok {
			return 1 + bytes.Count(data[:min(off, len(data))], []byte("\n"))
		}
		i := strings.LastIndexByte(p, '/')
		if i < 0 {
			return 0
		}
		p = p[:i]
	}
}

// formatJSON indents the text with two spaces and keeps the order of the keys and every value as written.
func formatJSON(text []byte) ([]byte, error) {
	var buf bytes.Buffer
	if err := json.Indent(&buf, bytes.TrimSpace(text), "", "  "); err != nil {
		return nil, err
	}
	buf.WriteByte('\n')
	return buf.Bytes(), nil
}

// postedJSON reads the text and the fingerprint of the page it was made on.
func postedJSON(r *http.Request) (text, fingerprint string, ok bool) {
	if err := r.ParseForm(); err != nil {
		return "", "", false
	}
	return r.PostFormValue("text"), r.PostFormValue("fingerprint"), true
}

// checkJSONRoute answers the check made while the person types: the problems and the buttons, as one fragment.
func (s *Server) checkJSONRoute(w http.ResponseWriter, r *http.Request) {
	text, fp, ok := postedJSON(r)
	if !ok {
		http.Error(w, textUnreadable, http.StatusBadRequest)
		return
	}
	s.fragment(w, r, "jsonStatus", viewOf(text, fp))
}

// formatJSONRoute pretty-prints the text; a text that is not valid JSON stays as typed and says why.
func (s *Server) formatJSONRoute(w http.ResponseWriter, r *http.Request) {
	text, fp, ok := postedJSON(r)
	if !ok {
		http.Error(w, textUnreadable, http.StatusBadRequest)
		return
	}
	if out, err := formatJSON([]byte(text)); err == nil {
		text = string(out)
	}
	s.fragment(w, r, "jsonBody", viewOf(text, fp))
}

// fragment draws one template of the page, not the page, with the server's path prefix in its addresses.
func (s *Server) fragment(w http.ResponseWriter, r *http.Request, name string, v *jsonView) {
	var buf bytes.Buffer
	if err := templates.ExecuteTemplate(&buf, name, jsonData(v, sessionOf(r).csrf)); err != nil {
		http.Error(w, "the page could not be drawn", http.StatusInternalServerError)
		return
	}
	w.Header().Set(headerContentType, contentTypeHTML)
	_, _ = w.Write(s.prefixed(buf.Bytes()))
}

// saveJSON saves the text as the whole settings file.
func (s *Server) saveJSON(w http.ResponseWriter, r *http.Request) {
	text, fp, ok := postedJSON(r)
	sel := selection{cat: catJSON, text: text, hasText: true, fp: fp}
	if !ok {
		s.renderStatus(w, r, http.StatusBadRequest, selection{cat: catJSON}, "", []string{textUnreadable}, nil)
		return
	}
	if problems := checkJSON([]byte(text)); len(problems) > 0 {
		s.renderStatus(w, r, http.StatusUnprocessableEntity, sel, "", []string{"nothing was saved"}, nil)
		return
	}
	var next config.File
	if err := json.Unmarshal([]byte(text), &next); err != nil {
		s.renderStatus(w, r, http.StatusUnprocessableEntity, sel, "", []string{"nothing was saved: " + sanitize.Clean(err.Error())}, nil)
		return
	}
	out, err := s.submitJSON(fp, &next)
	switch {
	case errors.Is(err, errFileChanged):
		s.renderStatus(w, r, http.StatusUnprocessableEntity, sel, "", []string{"the file changed on disk since this page was drawn; reload it to see the changes (your text stays here until you do)", "nothing was saved"}, nil)
	case err != nil:
		s.renderStatus(w, r, http.StatusUnprocessableEntity, sel, "", []string{"nothing was saved: " + plainIOError(err)}, nil)
	case out == pending:
		s.render(w, r, sel, pendingMessage)
	default:
		w.Header().Set("HX-Push-Url", s.prefix+"/"+catJSON)
		s.render(w, r, selection{cat: catJSON}, "saved")
	}
}

// submitJSON replaces the whole file with next if the file is still the version the page showed. A command or a
// credential that next adds or changes waits for the terminal, as it does for the forms; against a file that cannot be
// read, everything in next is new.
func (s *Server) submitJSON(want string, next *config.File) (outcome, error) {
	base, err := s.opts.Store.Fingerprint()
	if err != nil {
		return saved, err
	}
	if hex.EncodeToString(base[:]) != want {
		return saved, errFileChanged
	}
	cur, err := s.opts.Store.Load()
	if err != nil {
		cur = &config.File{}
	}
	if err := validate(next); err != nil {
		return saved, err
	}
	if cs := confirmations(cur, next, s.discoveredByName()); len(cs) > 0 {
		s.queue(cs, nil, next, base)
		return pending, nil
	}
	if err := s.opts.Store.ReplaceIfUnchanged(base, next); err != nil {
		if errors.Is(err, config.ErrChanged) {
			return saved, errFileChanged
		}
		return saved, err
	}
	s.notifySaved()
	return saved, nil
}

// plainIOError says why a file could not be read or written, in words: "the settings file could not be read: permission
// denied", without the path or the wrapping of the error chain.
func plainIOError(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return "the settings file could not be read or written: " + sanitize.Clean(pe.Err.Error())
	}
	return sanitize.Clean(err.Error())
}
