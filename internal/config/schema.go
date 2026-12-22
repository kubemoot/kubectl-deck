package config

import (
	"bytes"
	_ "embed" // the schema is part of the binary
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

// SchemaID is where the schema is published; the file's $schema names it so editors complete the file.
const SchemaID = "https://kubemoot.github.io/kubectl-deck/settings.schema.json"

//go:embed schema/settings.schema.json
var schemaJSON []byte

// Schema returns the JSON Schema (draft 2020-12) that validates a settings file.
func Schema() []byte { return append([]byte(nil), schemaJSON...) }

var messagePrinter = message.NewPrinter(language.English)

var (
	compileOnce sync.Once
	compiled    *jsonschema.Schema
	compileErr  error
)

func compiledSchema() (*jsonschema.Schema, error) {
	compileOnce.Do(func() {
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schemaJSON))
		if err != nil {
			compileErr = err
			return
		}
		c := jsonschema.NewCompiler()
		if err := c.AddResource(SchemaID, doc); err != nil {
			compileErr = err
			return
		}
		compiled, compileErr = c.Compile(SchemaID)
	})
	return compiled, compileErr
}

// Validate checks the file's bytes against the schema and the rules a schema cannot state
// (unique names, a known kind of target). It returns every problem it finds, one per line.
func Validate(data []byte) error {
	sch, err := compiledSchema()
	if err != nil {
		return fmt.Errorf("the embedded schema is broken: %w", err)
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("the file is not valid JSON: %w", err)
	}
	if err := sch.Validate(inst); err != nil {
		return schemaProblems(err, data)
	}
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return fmt.Errorf("the file does not match the schema: %w", err)
	}
	return f.check()
}

// SchemaError is what Validate returns when the schema refuses the file. Detail is the schema's own lines, for the
// command line; Plain says in words the problems a person can fix without reading a schema (an entry that mixes the
// fields of two kinds, an address with no scheme), each on the field it concerns. A form reads Plain and maps Detail.
type SchemaError struct {
	Detail, Plain []string
}

// Error lists every line, one per line.
func (e *SchemaError) Error() string {
	return strings.Join(append(append([]string(nil), e.Detail...), e.Plain...), "\n")
}

func schemaProblems(err error, data []byte) error {
	var verr *jsonschema.ValidationError
	if !errors.As(err, &verr) {
		return err
	}
	var lines []string
	collect(verr, &lines)
	sort.Strings(lines)
	if len(lines) == 0 {
		return errors.New("the file does not match the schema")
	}
	return &SchemaError{Detail: dedupe(lines), Plain: entryProblems(data)}
}

func collect(v *jsonschema.ValidationError, out *[]string) {
	if len(v.Causes) == 0 {
		loc := "/" + strings.Join(v.InstanceLocation, "/")
		*out = append(*out, fmt.Sprintf("%s: %s", loc, v.ErrorKind.LocalizedString(messagePrinter)))
		return
	}
	for _, c := range v.Causes {
		collect(c, out)
	}
}

func dedupe(in []string) []string {
	out := in[:0]
	for i, s := range in {
		if i == 0 || s != in[i-1] {
			out = append(out, s)
		}
	}
	return out
}
