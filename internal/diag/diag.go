// Package diag holds Beak diagnostics: errors and warnings as data (spec.md section 13).
//
// A Diagnostic has a stable code (E1xx for syntax), a position, a one-line message and optional
// expected/got text and fix ops. It prints as one compact text line for terminals or as one JSON
// object per line with --json.
package diag

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
)

// MaxErrors is how many errors one file reports before the parser stops.
const MaxErrors = 50

// Pos is a position in a source file. Off is a 0-based byte offset; Line and Col are 1-based, and
// Col counts characters (runes), not bytes.
type Pos struct {
	Off  int
	Line int
	Col  int
}

// String gives "line:col".
func (p Pos) String() string { return strconv.Itoa(p.Line) + ":" + strconv.Itoa(p.Col) }

// FixOp is one edit op (spec.md section 5.4). Syntax errors rarely carry one in M1a.
type FixOp struct {
	Op     string `json:"op"`
	ID     string `json:"id,omitempty"`
	Text   string `json:"text,omitempty"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
	Name   string `json:"name,omitempty"`
}

// Diagnostic is one error or warning.
type Diagnostic struct {
	Code     string  // E107, W305
	File     string  // project-relative path, forward slashes
	Pos      Pos     // where; used for "at" when ID is empty
	ID       string  // node id, when the node has one (M1b); then "at" is "#id"
	Msg      string  // one line of plain text
	Expected string  // Beak text form, optional
	Got      string  // Beak text form, optional
	Fix      []FixOp // optional
	Sum      string  // checksum the fix applies to, optional
}

// At gives the "at" field: "#id" when the node has an id, else "line:col".
func (d Diagnostic) At() string {
	if d.ID != "" {
		return "#" + d.ID
	}
	return d.Pos.String()
}

// IsWarning reports whether the code is a warning (W...). Warnings never change the exit code.
func (d Diagnostic) IsWarning() bool { return len(d.Code) > 0 && d.Code[0] == 'W' }

// Text gives the compact one-line terminal form (spec.md section 12):
//
//	E107 src/plan.beak:12:5 expected ->, got =
func (d Diagnostic) Text() string {
	var b bytes.Buffer
	b.WriteString(d.Code)
	b.WriteByte(' ')
	if d.File != "" {
		b.WriteString(d.File)
		b.WriteByte(':')
	}
	b.WriteString(d.Pos.String())
	if d.ID != "" {
		b.WriteString(" #")
		b.WriteString(d.ID)
	}
	b.WriteByte(' ')
	b.WriteString(d.Msg)
	return b.String()
}

// jsonDiag fixes the field order of the JSON form.
type jsonDiag struct {
	Code     string  `json:"code"`
	File     string  `json:"file"`
	At       string  `json:"at"`
	Msg      string  `json:"msg"`
	Expected string  `json:"expected,omitempty"`
	Got      string  `json:"got,omitempty"`
	Fix      []FixOp `json:"fix,omitempty"`
	Sum      string  `json:"sum,omitempty"`
}

// MarshalJSON gives the spec's JSON object (spec.md section 13).
func (d Diagnostic) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(jsonDiag{d.Code, d.File, d.At(), d.Msg, d.Expected, d.Got, d.Fix, d.Sum}); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}

// JSON gives the JSON form as one line.
func (d Diagnostic) JSON() string {
	b, err := d.MarshalJSON()
	if err != nil {
		return `{"code":"E901","file":"","at":"0:0","msg":"cannot encode diagnostic"}`
	}
	return string(b)
}

// List collects diagnostics for one file. It keeps at most MaxErrors errors and drops a second
// error at a position that already has one (to avoid cascades).
type List struct {
	File      string
	Items     []Diagnostic
	errors    int
	Truncated bool // more errors were found than MaxErrors
	seen      map[int]bool
	quiet     [][2]int // byte ranges where errors are already explained
}

// Quiet drops later errors that fall in [from,to]: an earlier error already explains them (an
// unclosed bracket, for example).
func (l *List) Quiet(from, to int) { l.quiet = append(l.quiet, [2]int{from, to}) }

// Add records a diagnostic and reports whether it was kept.
func (l *List) Add(d Diagnostic) bool {
	if d.File == "" {
		d.File = l.File
	}
	if !d.IsWarning() {
		if l.seen[d.Pos.Off] {
			return false
		}
		for _, q := range l.quiet {
			if d.Pos.Off >= q[0] && d.Pos.Off <= q[1] {
				return false
			}
		}
		if l.errors >= MaxErrors {
			l.Truncated = true
			return false
		}
		l.errors++
		if l.seen == nil {
			l.seen = map[int]bool{}
		}
		l.seen[d.Pos.Off] = true
	}
	l.Items = append(l.Items, d)
	return true
}

// Sort orders the diagnostics by checking phase (Phase: types, effects, contracts, examples and
// specs), then by position (stable).
func (l *List) Sort() {
	sort.SliceStable(l.Items, func(i, j int) bool {
		a, b := l.Items[i], l.Items[j]
		if pa, pb := Phase(a.Code), Phase(b.Code); pa != pb {
			return pa < pb
		}
		return a.Pos.Off < b.Pos.Off
	})
}

// Errorf adds an error with expected and got left empty.
func (l *List) Errorf(code string, pos Pos, format string, args ...any) bool {
	return l.Add(Diagnostic{Code: code, Pos: pos, Msg: fmt.Sprintf(format, args...)})
}

// Errors is the number of errors kept (warnings not counted).
func (l *List) Errors() int { return l.errors }

// Full reports whether the error cap is reached.
func (l *List) Full() bool { return l.errors >= MaxErrors }
