package types

import (
	_ "embed"
	"strings"

	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/diag"
	"github.com/jhalek90/beak/internal/parser"
)

//go:embed prelude.txt
var preludeText string

// preludeSource turns the prelude table into a parsable Beak module: each `fn` line gets a body
// `()`, and `fn json.decode` becomes `fn json__decode`.
func preludeSource() string {
	var b strings.Builder
	b.WriteString("module prelude\n  intent \"prelude\"\n")
	for _, line := range strings.Split(preludeText, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(line, "fn ") {
			name := line[3:]
			if i := strings.IndexAny(name, "<("); i > 0 {
				name = strings.Replace(name[:i], ".", "__", 1) + name[i:]
			}
			b.WriteString("fn " + name + "\n  ()\n")
			continue
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}

// PreludeError is set when the embedded prelude does not parse or check (a toolchain bug).
var PreludeError string

func loadPrelude(p *Program) *module {
	f, dl := parser.ParseFile("prelude", preludeSource())
	m := &module{name: "", types: map[string]*TypeDecl{}, aliases: map[string]*aliasInfo{},
		fns: map[string][]*FnSig{}, cases: map[string][]*CaseInfo{}, uses: map[string]*module{}}
	m.file = &File{Name: "prelude", Src: preludeSource(), AST: f}
	m.info = &Info{File: m.file, Diags: &diag.List{File: "prelude"}}
	if dl.Errors() > 0 {
		PreludeError = dl.Items[0].Text()
		return m
	}
	// declare: like a user module, but functions may be overloaded
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.TypeDecl:
			td := &TypeDecl{Name: d.Name, Params: d.Params, Node: d}
			m.types[d.Name] = td
		case *ast.EnumDecl:
			td := &TypeDecl{Name: d.Name, Params: d.Params, Enum: true, Node: d}
			for i, c := range d.Cases {
				ci := &CaseInfo{Name: c.Name, Enum: td, Index: i}
				td.Cases = append(td.Cases, ci)
				m.cases[c.Name] = append(m.cases[c.Name], ci)
			}
			m.types[d.Name] = td
		case *ast.FnDecl:
			name := strings.Replace(d.Name, "__", ".", 1)
			m.fns[name] = append(m.fns[name], &FnSig{Name: name, Node: d})
		}
	}
	p.prelude = m
	// signatures: reuse the user path, then fill every overload
	r := &reporter{m: m}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.TypeDecl, *ast.EnumDecl:
			saved := m.fns
			m.fns = map[string][]*FnSig{}
			p.signaturesOf(r, m, d)
			m.fns = saved
		case *ast.FnDecl:
			name := strings.Replace(d.Name, "__", ".", 1)
			for _, sig := range m.fns[name] {
				if sig.Node == d {
					p.fillSig(r, m, sig, d)
				}
			}
		}
	}
	if m.info.Diags.Errors() > 0 {
		PreludeError = m.info.Diags.Items[0].Text()
	}
	return m
}

// signaturesOf runs the signature pass on one declaration.
func (p *Program) signaturesOf(r *reporter, m *module, d ast.Decl) {
	saved := m.file.AST.Decls
	m.file.AST.Decls = []ast.Decl{d}
	p.signatures(m)
	m.file.AST.Decls = saved
}

// fillSig resolves a function signature from its declaration.
func (p *Program) fillSig(r *reporter, m *module, sig *FnSig, d *ast.FnDecl) {
	tp := p.typeParams(r, d, d.TParams)
	sig.TParams = d.TParams
	sig.PNames, sig.Params = nil, nil
	for _, pr := range d.Params {
		sig.PNames = append(sig.PNames, pr.Name)
		sig.Params = append(sig.Params, p.resolveType(r, m, pr.Type, tp))
	}
	if d.Ret != nil {
		sig.Ret = p.resolveType(r, m, d.Ret, tp)
	} else {
		sig.Ret = tUnit
	}
	if d.Effects != nil {
		for _, e := range d.Effects.List {
			sig.Effects = append(sig.Effects, e.Name)
		}
	}
	sig.Cons = map[string]Constraint{}
	if m.name == "" {
		for _, t := range d.TParams {
			switch t {
			case "N":
				sig.Cons[t] = CNum
			case "O":
				sig.Cons[t] = COrd
			}
		}
	}
}

// PreludeNames lists the prelude functions and types, for docs and tests.
func PreludeNames() (fns []string, types []string) {
	p := &Program{mods: map[string]*module{}}
	m := loadPrelude(p)
	for n := range m.fns {
		fns = append(fns, n)
	}
	for n := range m.types {
		types = append(types, n)
	}
	return fns, types
}
