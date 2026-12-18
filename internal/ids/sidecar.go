package ids

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Version is the sidecar format version written on its first line.
const Version = 1

// Row is one sidecar record: an id and the anchor that re-attaches it.
type Row struct {
	ID   string
	Path []int
	Kind string
	FP   string
	Name string // optional
}

// Sidecar is the parsed content of one .beak/ids/<path>.ids file.
type Sidecar struct {
	Sum  string // checksum of the canonical text the rows describe
	Next int    // the next free id number; ids below it are used or retired
	Rows []Row  // sorted by path
}

// Kinds lists every node kind a sidecar row may name (docs/ids.md).
var Kinds = map[string]bool{
	"module": true, "use": true, "type": true, "enum": true, "fn": true, "example": true, "spec": true,
	"field": true, "case": true, "intent": true, "needs": true, "req": true, "ens": true, "forall": true, "given": true, "expect": true,
	"row": true, "arm": true, "let": true, "var": true, "set": true, "expr": true, "if": true,
	"match": true, "select": true, "for": true, "while": true, "return": true, "break": true,
	"continue": true,
}

// Text gives the sidecar's file content: deterministic, one row per line, sorted by path.
func (s *Sidecar) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "beak-ids %d\nsum %s\nnext %s\n", Version, s.Sum, FormatID(s.Next))
	rows := append([]Row(nil), s.Rows...)
	sort.SliceStable(rows, func(i, j int) bool { return lessPath(rows[i].Path, rows[j].Path) })
	for _, r := range rows {
		b.WriteString(r.ID)
		b.WriteByte(' ')
		b.WriteString(PathString(r.Path))
		b.WriteByte(' ')
		b.WriteString(r.Kind)
		b.WriteByte(' ')
		b.WriteString(r.FP)
		if r.Name != "" {
			b.WriteByte(' ')
			b.WriteString(r.Name)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func lessPath(a, b []int) bool {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return len(a) < len(b)
}

// ParseError is a corrupt sidecar (E505).
type ParseError struct {
	Line int
	Msg  string
}

func (e *ParseError) Error() string { return fmt.Sprintf("line %d: %s", e.Line, e.Msg) }

// Parse reads sidecar text. It checks the header, every row's fields, that ids are unique and
// below next, that paths are unique and that every path's parent is present.
func Parse(text string) (*Sidecar, error) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if n := len(lines); n > 0 && lines[n-1] == "" {
		lines = lines[:n-1]
	}
	bad := func(i int, format string, args ...any) error {
		return &ParseError{Line: i + 1, Msg: fmt.Sprintf(format, args...)}
	}
	if len(lines) < 3 {
		return nil, bad(len(lines), "missing header lines (beak-ids, sum, next)")
	}
	if lines[0] != "beak-ids "+strconv.Itoa(Version) {
		return nil, bad(0, "first line must be %q", "beak-ids "+strconv.Itoa(Version))
	}
	s := &Sidecar{}
	if v, ok := strings.CutPrefix(lines[1], "sum "); !ok || !isHex(v, 8) {
		return nil, bad(1, "second line must be sum and 8 hex digits")
	} else {
		s.Sum = v
	}
	if v, ok := strings.CutPrefix(lines[2], "next "); !ok {
		return nil, bad(2, "third line must be next and a base-36 number")
	} else if n, ok := ParseID(v); !ok {
		return nil, bad(2, "bad next number %q", v)
	} else {
		s.Next = n
	}
	ids := map[string]bool{}
	paths := map[string]bool{}
	for i := 3; i < len(lines); i++ {
		f := strings.Split(lines[i], " ")
		if len(f) != 4 && len(f) != 5 {
			return nil, bad(i, "a row is: id path kind fingerprint [name]")
		}
		r := Row{ID: f[0], Kind: f[2], FP: f[3]}
		if len(f) == 5 {
			r.Name = f[4]
		}
		n, ok := ParseID(r.ID)
		if !ok {
			return nil, bad(i, "bad id %q", r.ID)
		}
		if n >= s.Next {
			return nil, bad(i, "id %s is not below next %s", r.ID, FormatID(s.Next))
		}
		if ids[r.ID] {
			return nil, bad(i, "id %s appears twice", r.ID)
		}
		ids[r.ID] = true
		for _, part := range strings.Split(f[1], ".") {
			x, err := strconv.Atoi(part)
			if err != nil || x < 0 || strconv.Itoa(x) != part {
				return nil, bad(i, "bad path %q", f[1])
			}
			r.Path = append(r.Path, x)
		}
		if paths[f[1]] {
			return nil, bad(i, "path %s appears twice", f[1])
		}
		paths[f[1]] = true
		if len(r.Path) > 1 && !paths[PathString(r.Path[:len(r.Path)-1])] {
			return nil, bad(i, "path %s has no parent row before it", f[1])
		}
		if !Kinds[r.Kind] {
			return nil, bad(i, "unknown kind %q", r.Kind)
		}
		if !isHex(r.FP, 4) {
			return nil, bad(i, "bad fingerprint %q", r.FP)
		}
		s.Rows = append(s.Rows, r)
	}
	return s, nil
}

func isHex(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for i := 0; i < n; i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// ---- projects and files ----

// ErrNoProject means no beak.toml was found above a file.
var ErrNoProject = errors.New("no beak.toml in this directory or above it")

// Project locates a source file in its project.
type Project struct {
	Root    string // directory holding beak.toml
	Rel     string // the file's path relative to Root, forward slashes
	Sidecar string // the sidecar file: Root/.beak/ids/<Rel>.ids
}

// FindRoot gives the nearest directory at or above dir that holds beak.toml.
func FindRoot(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for {
		if st, err := os.Stat(filepath.Join(dir, "beak.toml")); err == nil && !st.IsDir() {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", ErrNoProject
		}
		dir = parent
	}
}

// Locate finds the project of a source file: the nearest directory at or above it holding
// beak.toml.
func Locate(file string) (*Project, error) {
	abs, err := filepath.Abs(file)
	if err != nil {
		return nil, err
	}
	dir, err := FindRoot(filepath.Dir(abs))
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(dir, abs)
	if err != nil {
		return nil, err
	}
	rel = filepath.ToSlash(rel)
	return &Project{Root: dir, Rel: rel, Sidecar: filepath.Join(dir, ".beak", "ids", filepath.FromSlash(rel)+".ids")}, nil
}

// Load reads a project file's sidecar. It returns (nil, nil) when there is none.
func (p *Project) Load() (*Sidecar, error) {
	data, err := os.ReadFile(p.Sidecar)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return Parse(string(data))
}

// Save writes the sidecar, creating its directory. It writes only when the content changed and
// reports whether it did.
func (p *Project) Save(s *Sidecar) (bool, error) {
	text := s.Text()
	if old, err := os.ReadFile(p.Sidecar); err == nil && strings.ReplaceAll(string(old), "\r\n", "\n") == text {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(p.Sidecar), 0o755); err != nil {
		return false, err
	}
	return true, os.WriteFile(p.Sidecar, []byte(text), 0o644)
}
