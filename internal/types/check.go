package types

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/diag"
	"github.com/jhalek90/beak/internal/ids"
)

// File is one parsed source file to check. The tree must come from a parse without errors.
// Nodes carry ids when a sidecar was attached (ast.Base.ID); diagnostics then point at ids and
// carry fixes. Sum is the file's checksum for fixes (optional).
type File struct {
	Name string
	Src  string
	AST  *ast.File
	Sum  string
}

// Info is the result of checking one file.
type Info struct {
	File  *File
	Diags *diag.List
	// Types holds the type of every checked expression.
	Types map[ast.Expr]*Type
	// Checks marks the expressions whose value flows into a refinement type that the checker
	// could not prove: the interpreter and the emitters insert a runtime check there (trap E615).
	Checks map[ast.Expr]*Type
	mod    *module
	// bindings in source order, per definition, for the types dump
	binds map[ast.Node][]binding
	// effects declared and used per function (beak show --effects)
	effects map[*ast.FnDecl]*fnEffects
	// Generators lists the spec parameters a generator must draw, in source order (M3 runs them)
	Generators []Generator
}

// Generator is one forall parameter of a spec: the interpreter draws values of Type that
// satisfy its refinements (spec.md 10.5).
type Generator struct {
	Spec  *ast.SpecDecl
	Param *ast.Param
	Type  *Type
}

type binding struct {
	kind string // let, var, given, param, for
	name string
	typ  *Type
	node ast.Node
}

// FnSig is a function signature.
type FnSig struct {
	Name    string
	Module  string // "" for the prelude
	TParams []string
	Cons    map[string]Constraint
	PNames  []string
	Params  []*Type
	Ret     *Type
	Effects []string
	Node    *ast.FnDecl
	Private bool
	// badEffects is set when the signature names an unknown effect (E303); the body's effects
	// are then not compared with it
	badEffects bool
}

type aliasInfo struct {
	decl     *ast.TypeDecl
	resolved *Type
	busy     bool
}

type module struct {
	name    string
	file    *File
	info    *Info
	types   map[string]*TypeDecl
	aliases map[string]*aliasInfo
	fns     map[string][]*FnSig
	cases   map[string][]*CaseInfo // bare case names visible in this module (own enums)
	uses    map[string]*module
	order   []*TypeDecl
	checked bool
}

// Program checks a set of modules that may use each other.
type Program struct {
	prelude *module
	mods    map[string]*module
	u       unifier
}

// builtinTypes are the predeclared type names that cannot be redefined (grammar 2.1).
var builtinTypes = map[string]bool{"Int": true, "Big": true, "Float": true, "Dec": true, "Str": true,
	"Bool": true, "Unit": true, "List": true, "Map": true, "Opt": true, "Result": true, "Chan": true,
	"Task": true, "Fn": true, "Entry": true, "Request": true, "Response": true}

// effectModules are the prelude modules whose name in a `given` installs a fake.
var effectModules = map[string]bool{"db": true, "clock": true, "random": true, "env": true,
	"fs": true, "log": true, "http": true, "task": true}

// preludeModules are the prelude modules reachable as m.f without `use`.
var preludeModules = map[string]bool{"json": true, "http": true, "db": true, "clock": true,
	"random": true, "env": true, "fs": true, "log": true}

// Check type-checks files that parsed without errors and gives one Info per file, in order.
func Check(files []*File) (infos []*Info) {
	defer func() {
		// a bug in the checker must not crash beak check: report it as E901 on the first file
		if r := recover(); r != nil {
			if len(infos) == 0 {
				panic(r)
			}
			infos[0].Diags.Add(diag.Diagnostic{Code: "E901", Pos: diag.Pos{Line: 1, Col: 1},
				Msg: fmt.Sprintf("internal error in the type checker: %v", r)})
		}
	}()
	p := &Program{mods: map[string]*module{}, prelude: sharedPrelude()}
	for _, f := range files {
		info := &Info{File: f, Diags: &diag.List{File: f.Name}, Types: map[ast.Expr]*Type{},
			Checks: map[ast.Expr]*Type{}, binds: map[ast.Node][]binding{}, effects: map[*ast.FnDecl]*fnEffects{}}
		infos = append(infos, info)
		if f.AST == nil || f.AST.Module == nil {
			continue
		}
		m := &module{name: f.AST.Module.Name, file: f, info: info, types: map[string]*TypeDecl{},
			aliases: map[string]*aliasInfo{}, fns: map[string][]*FnSig{}, cases: map[string][]*CaseInfo{},
			uses: map[string]*module{}}
		info.mod = m
		if base := strings.TrimSuffix(path.Base(f.Name), ".beak"); strings.HasSuffix(f.Name, ".beak") && base != m.name {
			info.Diags.Add(diag.Diagnostic{Code: "E801", Pos: f.AST.Module.Sp.Start, ID: f.AST.Module.ID,
				Expected: "module " + base, Got: "module " + m.name,
				Msg: "module " + m.name + " is in file " + base + ".beak: the names must match"})
		}
		if _, dup := p.mods[m.name]; dup {
			info.Diags.Add(diag.Diagnostic{Code: "E207", Pos: f.AST.Module.Sp.Start, ID: f.AST.Module.ID,
				Msg: "duplicate module " + m.name + ": another file defines a module with this name"})
			continue
		}
		p.mods[m.name] = m
	}
	// declarations first (all modules), then uses, then signatures, then bodies
	for _, info := range infos {
		if info.mod != nil {
			p.declare(info.mod)
		}
	}
	for _, info := range infos {
		if info.mod != nil {
			p.resolveUses(info.mod)
		}
	}
	p.checkCycles(infos)
	for _, info := range infos {
		if info.mod != nil {
			p.signatures(info.mod)
		}
	}
	for _, info := range infos {
		if info.mod != nil {
			p.checkNeeds(info.mod)
		}
	}
	for _, info := range infos {
		if info.mod != nil {
			p.bodies(info.mod)
			info.Diags.Sort()
		}
	}
	return infos
}

// ---- reporting ----

// reporter adds diagnostics for one file, pointing at the nearest node with an id.
type reporter struct {
	m     *module
	stack []ast.Node // line-level nodes, innermost last
}

func (r *reporter) idOf() (string, ast.Node) {
	for i := len(r.stack) - 1; i >= 0; i-- {
		if id := ast.NodeBase(r.stack[i]).ID; id != "" {
			return id, r.stack[i]
		}
	}
	return "", nil
}

func (r *reporter) push(n ast.Node) { r.stack = append(r.stack, n) }
func (r *reporter) pop()            { r.stack = r.stack[:len(r.stack)-1] }

// line gives the innermost line-level node.
func (r *reporter) line() ast.Node {
	if len(r.stack) == 0 {
		return nil
	}
	return r.stack[len(r.stack)-1]
}

func (r *reporter) report(code string, at ast.Node, expected, got string, fix []diag.FixOp, format string, args ...any) {
	if r.m == nil {
		return
	}
	id, _ := r.idOf()
	if b := ast.NodeBase(at); b.ID != "" {
		id = b.ID
	}
	d := diag.Diagnostic{Code: code, Pos: at.Span().Start, ID: id, Msg: fmt.Sprintf(format, args...),
		Expected: expected, Got: got, Fix: fix}
	if len(fix) > 0 {
		d.Sum = r.m.file.Sum
	}
	r.m.info.Diags.Add(d)
}

// src gives a node's source text.
func (r *reporter) src(n ast.Node) string {
	s := n.Span()
	text := r.m.file.Src
	if s.Start.Off < 0 || s.End > len(text) || s.Start.Off > s.End {
		return ""
	}
	return text[s.Start.Off:s.End]
}

// fixReplace builds a replace op on the innermost line-level node with an id, with the text of
// target replaced by repl. It gives nil when there is no id to address.
func (r *reporter) fixReplace(target ast.Node, repl string) []diag.FixOp {
	id, line := r.idOf()
	if id == "" {
		return nil
	}
	ls, ts := line.Span(), target.Span()
	if ts.Start.Off < ls.Start.Off || ts.End > ls.End {
		return nil
	}
	text := r.m.file.Src[ls.Start.Off:ts.Start.Off] + repl + r.m.file.Src[ts.End:ls.End]
	return []diag.FixOp{{Op: "replace", ID: id, Text: dedent(text, ls.Start.Col-1)}}
}

// dedent removes n leading spaces from every line after the first (the node's indentation), and
// trailing spaces and \r.
func dedent(text string, n int) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	pre := strings.Repeat(" ", n)
	for i := 1; i < len(lines); i++ {
		lines[i] = strings.TrimPrefix(lines[i], pre)
	}
	return strings.TrimRight(strings.Join(lines, "\n"), " \n")
}

// closest gives the candidate nearest to name by edit distance, if it is close enough to be a
// typo (at most 2 edits, and at most one edit per 3 letters).
func closest(name string, cands []string) string {
	best, bestD := "", 3
	cands = append([]string{}, cands...)
	sort.Strings(cands)
	for _, c := range cands {
		if c == name {
			continue
		}
		d := editDistance(name, c)
		if d < bestD && d*3 <= len(name) {
			best, bestD = c, d
		}
	}
	return best
}

func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// ---- declarations ----

func (p *Program) declare(m *module) {
	r := &reporter{m: m}
	f := m.file.AST
	examples := map[string]bool{}
	fnNames := map[string]bool{}
	for _, d := range f.Decls {
		r.push(d)
		switch d := d.(type) {
		case *ast.TypeDecl:
			if !p.newTypeName(r, m, d, d.Name) {
				break
			}
			if d.Alias != nil {
				m.aliases[d.Name] = &aliasInfo{decl: d}
				break
			}
			td := &TypeDecl{Name: d.Name, Module: m.name, Params: d.Params, Node: d}
			m.types[d.Name] = td
			m.order = append(m.order, td)
		case *ast.EnumDecl:
			if !p.newTypeName(r, m, d, d.Name) {
				break
			}
			td := &TypeDecl{Name: d.Name, Module: m.name, Params: d.Params, Enum: true, Node: d}
			seen := map[string]bool{}
			for i, c := range d.Cases {
				if seen[c.Name] {
					r.push(c)
					r.report("E207", c, "", c.Name, nil, "duplicate case %s in enum %s", c.Name, d.Name)
					r.pop()
					continue
				}
				seen[c.Name] = true
				ci := &CaseInfo{Name: c.Name, Enum: td, Index: i}
				td.Cases = append(td.Cases, ci)
				m.cases[c.Name] = append(m.cases[c.Name], ci)
			}
			m.types[d.Name] = td
			m.order = append(m.order, td)
		case *ast.FnDecl:
			if fnNames[d.Name] {
				r.report("E207", d, "", d.Name, nil, "duplicate function %s", d.Name)
				break
			}
			fnNames[d.Name] = true
			m.fns[d.Name] = []*FnSig{{Name: d.Name, Module: m.name, Node: d, Private: strings.HasPrefix(d.Name, "_")}}
			if d.Intent == nil && !strings.HasPrefix(d.Name, "_") && m.name != "" {
				r.report("E220", d, "intent \"...\"", "", nil, "function %s has no intent line (required unless the name starts with _)", d.Name)
			}
		case *ast.ExampleDecl:
			if s, ok := strValue(d.Name); ok {
				if examples["e:"+s] {
					r.report("E207", d, "", "", nil, "duplicate example name %q", s)
				}
				examples["e:"+s] = true
			}
		case *ast.SpecDecl:
			if s, ok := strValue(d.Name); ok {
				if examples["s:"+s] {
					r.report("E207", d, "", "", nil, "duplicate spec name %q", s)
				}
				examples["s:"+s] = true
			}
		}
		r.pop()
	}
}

func (p *Program) newTypeName(r *reporter, m *module, d ast.Node, name string) bool {
	if builtinTypes[name] && m.name != "" {
		r.report("E207", d, "", name, nil, "%s is a built-in type and cannot be redefined", name)
		return false
	}
	if _, ok := m.types[name]; ok {
		r.report("E207", d, "", name, nil, "duplicate type %s", name)
		return false
	}
	if _, ok := m.aliases[name]; ok {
		r.report("E207", d, "", name, nil, "duplicate type %s", name)
		return false
	}
	return true
}

func (p *Program) resolveUses(m *module) {
	r := &reporter{m: m}
	for _, u := range m.file.AST.Uses {
		r.push(u)
		if u.Name == m.name {
			r.report("E803", u, "", u.Name, nil, "module %s uses itself", u.Name)
		} else if dep, ok := p.mods[u.Name]; ok {
			m.uses[u.Name] = dep
		} else {
			r.report("E804", u, "", u.Name, nil, "unknown module %s: no file %s.beak is being checked", u.Name, u.Name)
		}
		r.pop()
	}
}

// checkCycles reports a use cycle once, on the first module of the cycle.
func (p *Program) checkCycles(infos []*Info) {
	state := map[*module]int{}
	var visit func(m *module, path []string) bool
	visit = func(m *module, path []string) bool {
		if state[m] == 2 {
			return false
		}
		if state[m] == 1 {
			r := &reporter{m: m}
			if uses := m.file.AST.Uses; len(uses) > 0 {
				r.push(uses[0])
				r.report("E803", uses[0], "", "", nil, "import cycle: %s", strings.Join(append(path, m.name), " -> "))
				r.pop()
			}
			return true
		}
		state[m] = 1
		names := make([]string, 0, len(m.uses))
		for n := range m.uses {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			if visit(m.uses[n], append(path, m.name)) {
				state[m] = 2
				return true
			}
		}
		state[m] = 2
		return false
	}
	for _, info := range infos {
		if info.mod != nil {
			visit(info.mod, nil)
		}
	}
}

// signatures resolves the fields, cases, aliases and function signatures of a module.
func (p *Program) signatures(m *module) {
	r := &reporter{m: m}
	for _, d := range m.file.AST.Decls {
		r.push(d)
		switch d := d.(type) {
		case *ast.TypeDecl:
			tp := p.typeParams(r, d, d.Params)
			if d.Alias != nil {
				if a := m.aliases[d.Name]; a != nil {
					p.alias(r, m, a)
				}
				break
			}
			td := m.types[d.Name]
			if td == nil || td.Node != d {
				break
			}
			seen := map[string]bool{}
			for _, f := range d.Fields {
				r.push(f)
				if seen[f.Name] {
					r.report("E207", f, "", f.Name, nil, "duplicate field %s in %s", f.Name, d.Name)
				} else {
					seen[f.Name] = true
					td.Fields = append(td.Fields, &FieldInfo{Name: f.Name, Type: p.resolveType(r, m, f.Type, tp)})
				}
				r.pop()
			}
		case *ast.EnumDecl:
			tp := p.typeParams(r, d, d.Params)
			td := m.types[d.Name]
			if td == nil || td.Node != d {
				break
			}
			for _, c := range d.Cases {
				ci := td.caseNamed(c.Name)
				if ci == nil || len(ci.Fields) > 0 {
					continue
				}
				r.push(c)
				seen := map[string]bool{}
				for _, f := range c.Fields {
					if seen[f.Name] {
						r.report("E207", f, "", f.Name, nil, "duplicate field %s in case %s", f.Name, c.Name)
						continue
					}
					seen[f.Name] = true
					ci.Fields = append(ci.Fields, &FieldInfo{Name: f.Name, Type: p.resolveType(r, m, f.Type, tp)})
				}
				r.pop()
			}
		case *ast.FnDecl:
			sigs := m.fns[d.Name]
			if len(sigs) == 0 || sigs[0].Node != d {
				break
			}
			seen := map[string]bool{}
			for _, pr := range d.Params {
				if seen[pr.Name] {
					r.report("E207", pr, "", pr.Name, nil, "duplicate parameter %s", pr.Name)
				}
				seen[pr.Name] = true
			}
			p.fillSig(r, m, sigs[0], d)
		}
		r.pop()
	}
}

func (p *Program) typeParams(r *reporter, d ast.Node, ps []string) map[string]bool {
	if len(ps) == 0 {
		return nil
	}
	tp := map[string]bool{}
	for _, n := range ps {
		if tp[n] {
			r.report("E207", d, "", n, nil, "duplicate type parameter %s", n)
		}
		tp[n] = true
	}
	return tp
}

func (p *Program) alias(r *reporter, m *module, a *aliasInfo) *Type {
	if a.resolved != nil {
		return a.resolved
	}
	if a.busy {
		r.report("E202", a.decl, "", a.decl.Name, nil, "type alias %s refers to itself", a.decl.Name)
		a.resolved = tErr
		return tErr
	}
	a.busy = true
	sub := &reporter{m: m, stack: []ast.Node{a.decl}}
	t := p.resolveType(sub, m, a.decl.Alias, p.typeParams(sub, a.decl, a.decl.Params))
	a.busy = false
	if a.resolved == nil {
		a.resolved = t
	}
	return a.resolved
}

// resolveType turns a type expression into a Type, reporting unknown names (E201), wrong
// argument counts (E209), refinements on the wrong type (E203) and unordered map keys (E218).
func (p *Program) resolveType(r *reporter, m *module, t ast.Type, tparams map[string]bool) *Type {
	switch t := t.(type) {
	case *ast.ParenType:
		return p.resolveType(r, m, t.Inner, tparams)
	case *ast.FnType:
		ft := &Type{Kind: KFn}
		for _, a := range t.Params {
			ft.Args = append(ft.Args, p.resolveType(r, m, a, tparams))
		}
		if t.Ret != nil {
			ft.Ret = p.resolveType(r, m, t.Ret, tparams)
		} else {
			ft.Ret = tUnit
		}
		if t.Effects != nil {
			p.checkEffectNames(r, t.Effects.List)
			for _, e := range t.Effects.List {
				ft.Effects = append(ft.Effects, e.Name)
			}
		}
		return ft
	case *ast.NamedType:
		base := p.namedType(r, m, t, tparams)
		if t.Refine == nil || base.Kind == KErr {
			return base
		}
		preds := p.refinement(r, t.Refine, base)
		if preds == nil {
			return base
		}
		return withRefine(base, preds)
	}
	return tErr
}

func (p *Program) namedType(r *reporter, m *module, t *ast.NamedType, tparams map[string]bool) *Type {
	var args []*Type
	for _, a := range t.Args {
		args = append(args, p.resolveType(r, m, a, tparams))
	}
	want := func(n int) bool {
		if len(args) != n {
			r.report("E209", t, fmt.Sprintf("%d type argument(s)", n), fmt.Sprintf("%d", len(args)), nil,
				"%s takes %d type argument(s), got %d", t.Name, n, len(args))
			return false
		}
		return true
	}
	if t.Module != "" {
		dep := m.uses[t.Module]
		if dep == nil {
			r.report("E201", t, "", t.Module, nil, "unknown module %s (add `use %s`)", t.Module, t.Module)
			return tErr
		}
		if td := dep.types[t.Name]; td != nil {
			if !want(len(td.Params)) {
				return tErr
			}
			return named(td, args...)
		}
		if a := dep.aliases[t.Name]; a != nil {
			return p.aliasUse(r, dep, a, t, args, want)
		}
		r.report("E201", t, "", t.Module+"."+t.Name, nil, "module %s has no type %s", t.Module, t.Name)
		return tErr
	}
	if tparams[t.Name] {
		if len(args) > 0 {
			r.report("E209", t, "0 type arguments", "", nil, "type parameter %s takes no type arguments", t.Name)
		}
		return &Type{Kind: KParam, Name: t.Name}
	}
	simple := map[string]*Type{"Int": tInt, "Big": tBig, "Float": tFloat, "Dec": tDec, "Str": tStr,
		"Bool": tBool, "Unit": tUnit}
	if s, ok := simple[t.Name]; ok {
		if !want(0) {
			return tErr
		}
		return s
	}
	switch t.Name {
	case "List", "Chan", "Task":
		if !want(1) {
			return tErr
		}
		k := map[string]Kind{"List": KList, "Chan": KChan, "Task": KTask}[t.Name]
		return &Type{Kind: k, Args: args}
	case "Map":
		if !want(2) {
			return tErr
		}
		if k := resolve(args[0]); k.Kind != KParam && !ordered(k) {
			r.report("E218", t.Args[0], "an ordered key type (Int Big Dec Str Bool or a payload-free enum)", k.String(), nil,
				"map key type %s has no order", k.String())
			return tErr
		}
		return mapOf(args[0], args[1])
	case "Fn":
		r.report("E202", t, "Fn(...)->T", t.Name, nil, "Fn needs a parameter list: Fn(Int)->Int")
		return tErr
	}
	if td := m.types[t.Name]; td != nil {
		if !want(len(td.Params)) {
			return tErr
		}
		return named(td, args...)
	}
	if a := m.aliases[t.Name]; a != nil {
		return p.aliasUse(r, m, a, t, args, want)
	}
	if p.prelude != nil && p.prelude != m {
		if td := p.prelude.types[t.Name]; td != nil {
			if !want(len(td.Params)) {
				return tErr
			}
			return named(td, args...)
		}
	}
	cands := p.typeNames(m, tparams)
	var fix []diag.FixOp
	if c := closest(t.Name, cands); c != "" {
		fix = r.fixReplaceName(t, t.Name, c)
		r.report("E201", t, c, t.Name, fix, "unknown type %s (did you mean %s?)", t.Name, c)
	} else {
		r.report("E201", t, "", t.Name, nil, "unknown type %s", t.Name)
	}
	return tErr
}

func (p *Program) aliasUse(r *reporter, m *module, a *aliasInfo, t *ast.NamedType, args []*Type, want func(int) bool) *Type {
	if !want(len(a.decl.Params)) {
		return tErr
	}
	at := p.alias(r, m, a)
	if len(a.decl.Params) == 0 {
		return at
	}
	sub := map[string]*Type{}
	for i, n := range a.decl.Params {
		sub[n] = args[i]
	}
	return subst(at, sub)
}

func (p *Program) typeNames(m *module, tparams map[string]bool) []string {
	var out []string
	for n := range builtinTypes {
		out = append(out, n)
	}
	for n := range m.types {
		out = append(out, n)
	}
	for n := range m.aliases {
		out = append(out, n)
	}
	for n := range tparams {
		out = append(out, n)
	}
	return out
}

// fixReplaceName replaces the first occurrence of old inside node n's text with repl.
func (r *reporter) fixReplaceName(n ast.Node, old, repl string) []diag.FixOp {
	s := r.src(n)
	i := strings.Index(s, old)
	if i < 0 {
		return nil
	}
	return r.fixReplace(n, s[:i]+repl+s[i+len(old):])
}

// refinement checks a refinement against its base type (E203) and converts the predicates.
func (p *Program) refinement(r *reporter, rf *ast.Refinement, base *Type) []*Pred {
	b := resolve(base)
	var out []*Pred
	for _, ap := range rf.Preds {
		pr := &Pred{Kind: ap.Kind, Op: ap.Op}
		switch ap.Kind {
		case ast.PredCmp, ast.PredRange:
			if !isNumeric(b.Kind) {
				r.report("E203", ap, "a number type (Int Big Float Dec)", b.String(), nil,
					"a comparison or range refinement needs a number type, not %s", b.String())
				return nil
			}
			k, lo, raw := refineLit(ap.Lo)
			if !p.litFits(k, b.Kind) || lo == nil {
				r.report("E203", ap, kindNames[b.Kind]+" literal", raw, nil,
					"refinement literal %s does not fit %s", raw, b.String())
				return nil
			}
			pr.Lo = lo
			if ap.Kind == ast.PredCmp {
				pr.Text = ap.Op + raw
			} else {
				k2, hi, raw2 := refineLit(ap.Hi)
				if !p.litFits(k2, b.Kind) || hi == nil {
					r.report("E203", ap, kindNames[b.Kind]+" literal", raw2, nil,
						"refinement literal %s does not fit %s", raw2, b.String())
					return nil
				}
				if hi.Cmp(lo) < 0 {
					r.report("E203", ap, "", raw+".."+raw2, nil, "empty range %s..%s", raw, raw2)
					return nil
				}
				pr.Hi = hi
				pr.Text = raw + ".." + raw2
			}
		case ast.PredLenCmp, ast.PredLenRange:
			if b.Kind != KStr && b.Kind != KList && b.Kind != KMap {
				r.report("E203", ap, "Str, List or Map", b.String(), nil, "a len refinement needs Str, List or Map, not %s", b.String())
				return nil
			}
			_, lo, raw := refineLit(ap.Lo)
			pr.Lo = lo
			if ap.Kind == ast.PredLenCmp {
				pr.Text = "len" + ap.Op + raw
			} else {
				_, hi, raw2 := refineLit(ap.Hi)
				pr.Hi = hi
				pr.Text = "len " + raw + ".." + raw2
			}
			if pr.Lo == nil || (pr.Hi == nil && ap.Kind == ast.PredLenRange) {
				return nil
			}
		case ast.PredRe:
			if b.Kind != KStr {
				r.report("E203", ap, "Str", b.String(), nil, "a re refinement needs Str, not %s", b.String())
				return nil
			}
			sl, _ := ap.Lo.(*ast.StrLit)
			pat, ok := "", false
			if sl != nil {
				pat, ok = strValue(sl)
				pr.Text = "re " + sl.Raw
			}
			if !ok {
				return nil
			}
			if !ReDialectOK(pat) {
				r.report("E223", ap, "a pattern in the portable regex dialect", pat, nil, "%s", patternProblem(pat))
				return nil
			}
			re, err := compileFull(pat)
			if err != nil {
				r.report("E203", ap, "a valid pattern", pat, nil, "bad pattern in re refinement: %v", err)
				return nil
			}
			pr.Re = re
		}
		out = append(out, pr)
	}
	return out
}

// litFits reports whether a refinement literal of kind k fits base type b. Int literals fit
// every number type (they are exact); other literals must match.
func (p *Program) litFits(k, b Kind) bool {
	if k == b {
		return true
	}
	return k == KInt && isNumeric(b)
}

// SetIDs copies the ids of attached sidecar nodes into the tree, so diagnostics can point at them.
func SetIDs(nodes []*ids.Node) {
	for _, n := range nodes {
		if n.AST != nil && n.ID != "" && !n.Inline {
			ast.NodeBase(n.AST).ID = n.ID
		}
	}
}
