package interp

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/types"
)

var (
	optDecl    = types.PreludeType("Opt")
	resultDecl = types.PreludeType("Result")
	entryDecl  = types.PreludeType("Entry")
	respDecl   = types.PreludeType("Response")
	fakeDecl   = types.PreludeType("Fake")
)

// Program is a set of checked modules ready to run.
type Program struct {
	Mods  map[string]*Module
	Order []*Module
}

// Module is one checked module.
type Module struct {
	Name string
	Info *types.Info
	Fns  map[string]*ast.FnDecl
	Uses map[string]*Module
	// checkAt marks the source offsets where a runtime-checked expression starts, so eval looks
	// in Info.Checks only there; lits caches literal values by offset
	checkAt []bool
	lits    []Value
}

// NewProgram prepares checked files (they must have no errors) for running.
func NewProgram(infos []*types.Info) *Program {
	p := &Program{Mods: map[string]*Module{}}
	for _, info := range infos {
		f := info.File.AST
		if f == nil || f.Module == nil {
			continue
		}
		m := &Module{Name: f.Module.Name, Info: info, Fns: map[string]*ast.FnDecl{}, Uses: map[string]*Module{},
			checkAt: make([]bool, len(info.File.Src)+1), lits: make([]Value, len(info.File.Src)+1)}
		for x := range info.Checks {
			if off := x.Span().Start.Off; off >= 0 && off < len(m.checkAt) {
				m.checkAt[off] = true
			}
		}
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FnDecl); ok {
				m.Fns[fd.Name] = fd
			}
		}
		p.Mods[m.Name] = m
		p.Order = append(p.Order, m)
	}
	for _, m := range p.Order {
		for _, u := range m.Info.File.AST.Uses {
			if um := p.Mods[u.Name]; um != nil {
				m.Uses[u.Name] = um
			}
		}
	}
	return p
}

// Trap is an unrecoverable runtime error (spec.md 7.6): a code, the node and a message.
type Trap struct {
	Code     string
	Msg      string
	File     string
	Node     ast.Node // where it happened
	Line     ast.Node // the innermost line-level node (it carries the id)
	Expected string
	Got      string
}

func (t *Trap) Error() string { return t.Code + " " + t.Msg }

// At gives the trap location: the node id when the line has one, else line:col.
func (t *Trap) At() string {
	if t.Line != nil {
		if id := ast.NodeBase(t.Line).ID; id != "" {
			return "#" + id
		}
	}
	if t.Node != nil {
		return t.Node.Span().Start.String()
	}
	return "1:1"
}

// Interp runs code of one Program with one set of fakes and one scheduler. It is not safe for
// concurrent use; Beak tasks run one at a time on it.
type Interp struct {
	prog  *Program
	fakes *fakes
	sched *sched
	// Steps counts evaluated statements and calls; MaxSteps (when > 0) traps E901 beyond it, so a
	// runaway loop in a generated or fuzzed program ends.
	Steps    int64
	MaxSteps int64
}

// New gives an interpreter with the default fakes (spec.md 10.4) and schedule 0.
func New(p *Program) *Interp {
	in := &Interp{prog: p, fakes: defaultFakes()}
	in.sched = newSched(in, 0)
	return in
}

// Log gives the lines captured by log.info.
func (in *Interp) Log() []string { return in.fakes.log }

// ---- environments ----

type env struct {
	names []string
	vals  []Value
	up    *env
	mod   *Module
}

func (e *env) child() *env { return &env{up: e, mod: e.mod} }

func (e *env) bind(name string, v Value) {
	if name == "_" || name == "" {
		return
	}
	e.names = append(e.names, name)
	e.vals = append(e.vals, v)
}

func (e *env) lookup(name string) (Value, bool) {
	for s := e; s != nil; s = s.up {
		for i := len(s.names) - 1; i >= 0; i-- {
			if s.names[i] == name {
				return s.vals[i], true
			}
		}
	}
	return nil, false
}

func (e *env) set(name string, v Value) {
	for s := e; s != nil; s = s.up {
		for i := len(s.names) - 1; i >= 0; i-- {
			if s.names[i] == name {
				s.vals[i] = v
				return
			}
		}
	}
}

// ---- traps ----

func (in *Interp) trap(code string, n ast.Node, e *env, format string, args ...interface{}) *Trap {
	t := &Trap{Code: code, Msg: fmt.Sprintf(format, args...), Node: n}
	if e != nil && e.mod != nil {
		t.File = e.mod.Info.File.Name
	}
	if tk := in.sched.cur; tk != nil {
		t.Line = tk.line
	}
	return t
}

func (in *Interp) fail(code string, n ast.Node, e *env, format string, args ...interface{}) {
	panic(in.trap(code, n, e, format, args...))
}

func (in *Interp) step(n ast.Node, e *env) {
	in.Steps++
	if in.MaxSteps > 0 && in.Steps > in.MaxSteps {
		in.fail("E901", n, e, "step limit of %d reached", in.MaxSteps)
	}
}

// ---- control flow ----

type ctrl uint8

const (
	cNone ctrl = iota
	cReturn
	cBreak
	cContinue
)

// tryReturn carries the Err or None that `?` returns from the enclosing function.
type tryReturn struct{ v Value }

// ctrlPanic carries a return out of a block-form if or match used as an expression.
type ctrlPanic struct {
	c ctrl
	v Value
}

// ---- statements ----

func (in *Interp) block(b *ast.Block, e *env) (Value, ctrl) {
	return in.stmts(b.Stmts, e.child())
}

func (in *Interp) stmts(ss []ast.Stmt, e *env) (Value, ctrl) {
	var v Value = Unit{}
	for _, s := range ss {
		var c ctrl
		v, c = in.exec(s, e)
		if c != cNone {
			return v, c
		}
	}
	return v, cNone
}

func (in *Interp) setLine(n ast.Node) {
	if t := in.sched.cur; t != nil {
		t.line = n
	}
}

// exec runs one statement; its value is the statement's value when it is an expression.
func (in *Interp) exec(s ast.Stmt, e *env) (Value, ctrl) {
	in.step(s, e)
	in.setLine(s)
	switch s := s.(type) {
	case *ast.Let:
		e.bind(s.Name, in.eval(s.Value, e))
		return Unit{}, cNone
	case *ast.Var:
		e.bind(s.Name, in.eval(s.Value, e))
		return Unit{}, cNone
	case *ast.Assign:
		e.set(s.Name, in.eval(s.Value, e))
		return Unit{}, cNone
	case *ast.ExprStmt:
		switch x := s.X.(type) {
		case *ast.If:
			if !x.Inline {
				return in.ifBlock(x, e)
			}
		case *ast.Match:
			if !x.Inline {
				return in.matchBlock(x, e)
			}
		}
		return in.eval(s.X, e), cNone
	case *ast.Block:
		return in.block(s, e)
	case *ast.For:
		return in.forStmt(s, e)
	case *ast.While:
		for {
			in.setLine(s)
			if !in.eval(s.Cond, e).(bool) {
				return Unit{}, cNone
			}
			v, c := in.block(s.Body, e)
			switch c {
			case cReturn:
				return v, c
			case cBreak:
				return Unit{}, cNone
			}
		}
	case *ast.Select:
		return in.selectStmt(s, e)
	case *ast.Return:
		var v Value = Unit{}
		if s.Value != nil {
			v = in.eval(s.Value, e)
		}
		return v, cReturn
	case *ast.Break:
		return Unit{}, cBreak
	case *ast.Continue:
		return Unit{}, cContinue
	case *ast.Given:
		v := in.eval(s.Value, e)
		if r, ok := v.(*Record); ok && r.fake != nil && isEffectModule(s.Name) {
			in.fakes.install(r.fake)
		}
		e.bind(s.Name, v)
		return Unit{}, cNone
	case *ast.Expect:
		return in.eval(s.Cond, e), cNone
	}
	in.fail("E901", s, e, "statement %T cannot run", s)
	return nil, cNone
}

func isEffectModule(n string) bool {
	switch n {
	case "db", "clock", "random", "env", "fs", "log", "http", "task":
		return true
	}
	return false
}

func (in *Interp) forStmt(s *ast.For, e *env) (Value, ctrl) {
	run := func(vals ...Value) (Value, ctrl, bool) {
		be := e.child()
		for i, n := range s.Names {
			be.bind(n, vals[i])
		}
		v, c := in.stmts(s.Body.Stmts, be)
		switch c {
		case cReturn:
			return v, c, true
		case cBreak:
			return Unit{}, cNone, true
		}
		return nil, cNone, false
	}
	switch it := in.eval(s.Iter, e).(type) {
	case *List:
		for _, x := range it.Elems {
			if v, c, stop := run(x); stop {
				return v, c
			}
		}
	case *Map:
		for i := range it.Keys {
			if v, c, stop := run(it.Keys[i], it.Vals[i]); stop {
				return v, c
			}
		}
	case *Chan:
		for {
			in.setLine(s)
			o := in.recv(it, s, e)
			if isCase(o, "None") {
				break
			}
			if v, c, stop := run(o.(*Case).Fields[0]); stop {
				return v, c
			}
		}
	}
	return Unit{}, cNone
}

func (in *Interp) ifBlock(x *ast.If, e *env) (Value, ctrl) {
	for _, br := range x.Branches {
		in.setLine(br)
		if in.eval(br.Cond, e).(bool) {
			return in.block(br.Body, e)
		}
	}
	if x.Else != nil {
		return in.block(x.Else, e)
	}
	return Unit{}, cNone
}

func (in *Interp) matchBlock(x *ast.Match, e *env) (Value, ctrl) {
	subj := make([]Value, len(x.Subjects))
	for i, s := range x.Subjects {
		subj[i] = in.eval(s, e)
	}
	for _, a := range x.Arms {
		ae := e.child()
		if !in.armMatches(a, subj, ae) {
			continue
		}
		in.setLine(a)
		if a.Body != nil {
			return in.block(a.Body, ae)
		}
		return in.eval(a.Value, ae), cNone
	}
	in.fail("E901", x, e, "no match arm matched (the checker should have caught it)")
	return nil, cNone
}

func (in *Interp) armMatches(a *ast.Arm, subj []Value, e *env) bool {
	for i, p := range a.Patterns {
		if i >= len(subj) || !in.patMatch(p, subj[i], e) {
			return false
		}
	}
	if a.Guard != nil {
		return in.eval(a.Guard, e).(bool)
	}
	return true
}

func (in *Interp) patMatch(p ast.Pattern, v Value, e *env) bool {
	switch p := p.(type) {
	case *ast.WildPat:
		return true
	case *ast.BindPat:
		e.bind(p.Name, v)
		return true
	case *ast.LitPat:
		lv := in.eval(p.Lit, e)
		if p.Neg {
			lv = in.neg(lv, p, e)
		}
		return Equal(lv, v)
	case *ast.CasePat:
		c, ok := v.(*Case)
		if !ok || c.Name() != p.Name {
			return false
		}
		for i, sp := range p.Args {
			if i < len(c.Fields) && !in.patMatch(sp, c.Fields[i], e) {
				return false
			}
		}
		return true
	}
	return false
}

// ---- expressions ----

func (in *Interp) eval(x ast.Expr, e *env) Value {
	v := in.eval1(x, e)
	if off := x.Span().Start.Off; off >= 0 && off < len(e.mod.checkAt) && !e.mod.checkAt[off] {
		return v
	}
	if t, ok := e.mod.Info.Checks[x]; ok {
		if why := refineFails(v, t, 0); why != "" {
			tr := in.trap("E615", x, e, "refinement check failed: %s", why)
			tr.Expected = t.Text(e.mod.Name)
			tr.Got = Literal(v)
			panic(tr)
		}
	}
	return v
}

func (in *Interp) typeOf(x ast.Expr, e *env) *types.Type {
	t := e.mod.Info.Types[x]
	if t == nil {
		return nil
	}
	return types.Resolved(t)
}

func (in *Interp) eval1(x ast.Expr, e *env) Value {
	switch x := x.(type) {
	case *ast.Ident:
		if v, ok := e.lookup(x.Name); ok {
			return v
		}
		if fd := e.mod.Fns[x.Name]; fd != nil {
			return &Func{decl: fd, mod: e.mod}
		}
		return &Func{builtin: x.Name, node: x, mod: e.mod}
	case *ast.BasicLit:
		return in.lit(x, e)
	case *ast.StrLit:
		if len(x.Parts) == 1 && x.Parts[0].X == nil {
			return x.Parts[0].Text
		}
		var b strings.Builder
		for _, p := range x.Parts {
			if p.X != nil {
				b.WriteString(Text(in.eval(p.X, e)))
			} else {
				b.WriteString(p.Text)
			}
		}
		return b.String()
	case *ast.Paren:
		return in.eval(x.X, e)
	case *ast.Unary:
		v := in.eval(x.X, e)
		if x.Op == "not" {
			return !v.(bool)
		}
		return in.neg(v, x, e)
	case *ast.Binary:
		return in.binary(x, e)
	case *ast.Is:
		c, ok := in.eval(x.X, e).(*Case)
		return ok && c.Name() == x.Case
	case *ast.Pipe:
		subject := in.eval(x.X, e)
		args := make([]Value, 0, len(x.Args)+1)
		args = append(args, subject)
		for _, a := range x.Args {
			args = append(args, in.eval(a, e))
		}
		v := in.callNamed(x.Module, x.Func, args, x, e)
		if x.Try {
			return in.try(v)
		}
		return v
	case *ast.Call:
		return in.call(x, e)
	case *ast.Selector:
		return in.selector(x, e)
	case *ast.Try:
		return in.try(in.eval(x.X, e))
	case *ast.ListLit:
		l := &List{Elems: make([]Value, len(x.Elems))}
		for i, el := range x.Elems {
			l.Elems[i] = in.eval(el, e)
		}
		return l
	case *ast.MapLit:
		ks := make([]Value, len(x.Entries))
		vs := make([]Value, len(x.Entries))
		for i, en := range x.Entries {
			ks[i] = in.eval(en.Key, e)
			vs[i] = in.eval(en.Value, e)
		}
		return mapFrom(ks, vs)
	case *ast.Shorthand:
		return &Func{path: x.Path}
	case *ast.RecordLit:
		t := in.typeOf(x, e)
		if t == nil || t.Kind != types.KNamed {
			in.fail("E901", x, e, "record type unknown")
		}
		r := &Record{Decl: t.Decl, Fields: make([]Value, len(t.Decl.Fields))}
		for _, fi := range x.Fields {
			var v Value
			if fi.Value == nil {
				v, _ = e.lookup(fi.Name)
			} else {
				v = in.eval(fi.Value, e)
			}
			for i, f := range t.Decl.Fields {
				if f.Name == fi.Name {
					r.Fields[i] = v
				}
			}
		}
		return r
	case *ast.Table:
		t := in.typeOf(x, e)
		if t == nil || t.Kind != types.KList || types.Resolved(t.Args[0]).Kind != types.KNamed {
			in.fail("E901", x, e, "table type unknown")
		}
		d := types.Resolved(t.Args[0]).Decl
		l := &List{}
		for _, row := range x.Rows {
			r := &Record{Decl: d, Fields: make([]Value, len(d.Fields))}
			for ci, col := range x.Cols {
				v := in.eval(row.Values[ci], e)
				for i, f := range d.Fields {
					if f.Name == col {
						r.Fields[i] = v
					}
				}
			}
			l.Elems = append(l.Elems, r)
		}
		return l
	case *ast.CaseLit:
		t := in.typeOf(x, e)
		if t == nil || t.Kind != types.KNamed || !t.Decl.Enum {
			in.fail("E901", x, e, "case %s: enum type unknown", x.Name)
		}
		ci := t.Decl.CaseNamed(x.Name)
		c := &Case{Decl: t.Decl, Index: ci.Index}
		if len(x.Args) > 0 {
			c.Fields = make([]Value, len(x.Args))
			for i, a := range x.Args {
				c.Fields[i] = in.eval(a, e)
			}
		}
		return c
	case *ast.AllCases:
		t := in.typeOf(x, e)
		d := types.Resolved(t.Args[0]).Decl
		l := &List{}
		for i := range d.Cases {
			l.Elems = append(l.Elems, &Case{Decl: d, Index: i})
		}
		return l
	case *ast.Lambda:
		return &Func{lam: x, env: e}
	case *ast.If:
		if x.Inline {
			if in.eval(x.Cond, e).(bool) {
				return in.eval(x.ThenX, e)
			}
			return in.eval(x.ElseX, e)
		}
		v, c := in.ifBlock(x, e)
		if c != cNone {
			panic(&ctrlPanic{c, v})
		}
		return v
	case *ast.Match:
		v, c := in.matchBlock(x, e)
		if c != cNone {
			panic(&ctrlPanic{c, v})
		}
		return v
	case *ast.Spawn:
		return in.spawn(x, e)
	}
	in.fail("E901", x, e, "expression %T cannot run", x)
	return nil
}

func (in *Interp) try(v Value) Value {
	c := v.(*Case)
	switch c.Name() {
	case "Some", "Ok":
		return c.Fields[0]
	}
	panic(&tryReturn{v})
}

func (in *Interp) lit(x *ast.BasicLit, e *env) Value {
	off := x.Sp.Start.Off
	cache := off >= 0 && off < len(e.mod.lits)
	if cache && e.mod.lits[off] != nil {
		return e.mod.lits[off]
	}
	raw := strings.ReplaceAll(x.Raw, "_", "")
	var v Value
	switch x.Kind {
	case ast.LitInt:
		r, ok := new(big.Int).SetString(raw, 0)
		if !ok || !r.IsInt64() {
			in.fail("E611", x, e, "Int literal %s out of range", x.Raw)
		}
		v = r.Int64()
	case ast.LitBig:
		r, ok := new(big.Int).SetString(strings.TrimSuffix(raw, "n"), 0)
		if !ok {
			in.fail("E901", x, e, "bad Big literal %s", x.Raw)
		}
		v = r
	case ast.LitFloat:
		f, err := strconv.ParseFloat(raw, 64)
		if err != nil && !math.IsInf(f, 0) {
			in.fail("E901", x, e, "bad Float literal %s", x.Raw)
		}
		v = f
	case ast.LitDec:
		d, ok := parseDec(raw)
		if !ok {
			in.fail("E901", x, e, "bad Dec literal %s", x.Raw)
		}
		v = in.decCheck(d, x, e)
	case ast.LitBool:
		v = raw == "true"
	case ast.LitUnit:
		v = Unit{}
	}
	if cache {
		e.mod.lits[off] = v
	}
	return v
}

// ---- selectors and calls ----

func (in *Interp) selector(x *ast.Selector, e *env) Value {
	v := in.eval(x.X, e)
	return in.field(v, x.Name, x, e)
}

func (in *Interp) field(v Value, name string, n ast.Node, e *env) Value {
	switch r := v.(type) {
	case *Record:
		for i, f := range r.Decl.Fields {
			if f.Name == name {
				return r.Fields[i]
			}
		}
	case *Case:
		if name == "name" {
			return r.Name()
		}
		for i, f := range r.Decl.Cases[r.Index].Fields {
			if f.Name == name {
				return r.Fields[i]
			}
		}
	}
	in.fail("E901", n, e, "no field %s on %s", name, Literal(v))
	return nil
}

func (in *Interp) isModuleName(name string, e *env) bool {
	if _, ok := e.mod.Uses[name]; ok {
		return true
	}
	switch name {
	case "json", "http", "db", "clock", "random", "env", "fs", "log":
		return true
	}
	return false
}

func (in *Interp) call(x *ast.Call, e *env) Value {
	switch fn := x.Fn.(type) {
	case *ast.Ident:
		if _, local := e.lookup(fn.Name); !local {
			return in.callNamed("", fn.Name, in.evalArgs(x.Args, e), x, e)
		}
	case *ast.Selector:
		if id, ok := fn.X.(*ast.Ident); ok && in.isModuleName(id.Name, e) {
			return in.callNamed(id.Name, fn.Name, in.evalArgs(x.Args, e), x, e)
		}
	}
	f := in.eval(x.Fn, e)
	return in.callValue(f, in.evalArgs(x.Args, e), x, e)
}

func (in *Interp) evalArgs(xs []ast.Expr, e *env) []Value {
	vs := make([]Value, len(xs))
	for i, a := range xs {
		vs[i] = in.eval(a, e)
	}
	return vs
}

// callNamed calls a function by name: a local function value, a function of the module (or of a
// used module), or a prelude function.
func (in *Interp) callNamed(module, name string, args []Value, n ast.Expr, e *env) Value {
	if module == "" {
		if v, ok := e.lookup(name); ok {
			return in.callValue(v, args, n, e)
		}
		if fd := e.mod.Fns[name]; fd != nil {
			return in.callFn(e.mod, fd, args, n, e)
		}
		return in.builtin(name, args, n, e)
	}
	if um := e.mod.Uses[module]; um != nil {
		if fd := um.Fns[name]; fd != nil {
			return in.callFn(um, fd, args, n, e)
		}
	}
	return in.builtin(module+"."+name, args, n, e)
}

// Func is a function value: a named function, a lambda, a field shorthand or a prelude function.
type Func struct {
	decl    *ast.FnDecl
	mod     *Module
	lam     *ast.Lambda
	env     *env
	path    []string
	builtin string
	node    ast.Expr
}

func (in *Interp) callValue(f Value, args []Value, n ast.Expr, e *env) Value {
	fn, ok := f.(*Func)
	if !ok {
		in.fail("E901", n, e, "%s is not a function", Literal(f))
	}
	switch {
	case fn.decl != nil:
		return in.callFn(fn.mod, fn.decl, args, n, e)
	case fn.lam != nil:
		in.step(fn.lam, e)
		le := fn.env.child()
		for i, p := range fn.lam.Params {
			if i < len(args) {
				le.bind(p, args[i])
			}
		}
		return in.eval(fn.lam.Body, le)
	case fn.path != nil:
		v := args[0]
		for _, p := range fn.path {
			v = in.field(v, p, n, e)
		}
		return v
	}
	ce := e
	if fn.mod != nil {
		ce = &env{mod: fn.mod}
	}
	return in.builtin(fn.builtin, args, n, ce)
}

// callFn calls a user function: req on entry (E613), the body, the structured wait for the tasks
// it spawned, then ens with result bound (E614).
func (in *Interp) callFn(m *Module, d *ast.FnDecl, args []Value, n ast.Expr, caller *env) (result Value) {
	in.step(d, caller)
	fe := &env{mod: m}
	for i, p := range d.Params {
		if i < len(args) {
			fe.bind(p.Name, args[i])
		}
	}
	tk := in.sched.cur
	saved := tk.line
	frame := &callFrame{}
	tk.frames = append(tk.frames, frame)
	for _, r := range d.Req {
		in.setLine(r)
		if !in.eval(r.Cond, fe).(bool) {
			t := in.trap("E613", r, fe, "req failed in %s: %s", d.Name, srcOf(m, r.Cond))
			t.Got = argsText(d, args)
			panic(t)
		}
	}
	result = in.runBody(d, fe)
	in.waitFrame(frame, d, fe)
	tk.frames = tk.frames[:len(tk.frames)-1]
	if len(d.Ens) > 0 {
		rv, check := result, true
		if c, ok := result.(*Case); ok && (c.Decl == optDecl || c.Decl == resultDecl) && retIsWrapper(d) {
			if c.Name() == "Some" || c.Name() == "Ok" {
				rv = c.Fields[0]
			} else {
				check = false
			}
		}
		if check {
			ee := fe.child()
			ee.bind("result", rv)
			for _, en := range d.Ens {
				in.setLine(en)
				if !in.eval(en.Cond, ee).(bool) {
					t := in.trap("E614", en, fe, "ens failed in %s: %s", d.Name, srcOf(m, en.Cond))
					t.Got = "result=" + Literal(rv) + " " + argsText(d, args)
					panic(t)
				}
			}
		}
	}
	tk.line = saved
	return result
}

func retIsWrapper(d *ast.FnDecl) bool {
	nt, ok := d.Ret.(*ast.NamedType)
	return ok && nt.Module == "" && (nt.Name == "Opt" || nt.Name == "Result")
}

func argsText(d *ast.FnDecl, args []Value) string {
	var parts []string
	for i, p := range d.Params {
		if i < len(args) {
			parts = append(parts, p.Name+"="+Literal(args[i]))
		}
	}
	return strings.Join(parts, " ")
}

func srcOf(m *Module, n ast.Node) string {
	sp := n.Span()
	src := m.Info.File.Src
	if sp.Start.Off >= 0 && sp.End <= len(src) && sp.Start.Off < sp.End {
		return src[sp.Start.Off:sp.End]
	}
	return ""
}

func (in *Interp) runBody(d *ast.FnDecl, fe *env) (result Value) {
	defer func() {
		if r := recover(); r != nil {
			switch s := r.(type) {
			case *tryReturn:
				result = s.v
			case *ctrlPanic:
				if s.c == cReturn {
					result = s.v
					return
				}
				panic(r)
			default:
				panic(r)
			}
		}
	}()
	v, _ := in.stmts(d.Body.Stmts, fe)
	return v
}

// ---- operators ----

func (in *Interp) neg(v Value, n ast.Node, e *env) Value {
	switch x := v.(type) {
	case int64:
		if x == math.MinInt64 {
			in.fail("E611", n, e, "Int overflow: -(%d)", x)
		}
		return -x
	case *big.Int:
		return new(big.Int).Neg(x)
	case float64:
		return -x
	case Dec:
		return Dec{Unscaled: new(big.Int).Neg(x.Unscaled), Scale: x.Scale}
	}
	in.fail("E901", n, e, "cannot negate %s", Literal(v))
	return nil
}

func (in *Interp) binary(x *ast.Binary, e *env) Value {
	switch x.Op {
	case "and":
		return in.eval(x.X, e).(bool) && in.eval(x.Y, e).(bool)
	case "or":
		return in.eval(x.X, e).(bool) || in.eval(x.Y, e).(bool)
	}
	a := in.eval(x.X, e)
	b := in.eval(x.Y, e)
	return in.binop(x.Op, a, b, x, e)
}

func (in *Interp) binop(op string, a, b Value, n ast.Node, e *env) Value {
	switch op {
	case "==":
		return Equal(a, b)
	case "!=":
		return !Equal(a, b)
	case "<":
		return less(a, b)
	case "<=":
		return less(a, b) || Equal(a, b)
	case ">":
		return less(b, a)
	case ">=":
		return less(b, a) || Equal(a, b)
	case "in":
		switch c := b.(type) {
		case *List:
			for _, el := range c.Elems {
				if Equal(el, a) {
					return true
				}
			}
			return false
		case *Map:
			_, ok := c.Get(a)
			return ok
		case string:
			return strings.Contains(c, a.(string))
		}
	}
	switch x := a.(type) {
	case int64:
		return in.intOp(op, x, b.(int64), n, e)
	case *big.Int:
		y := b.(*big.Int)
		r := new(big.Int)
		switch op {
		case "+":
			return r.Add(x, y)
		case "-":
			return r.Sub(x, y)
		case "*":
			return r.Mul(x, y)
		case "/", "%":
			if y.Sign() == 0 {
				in.fail("E612", n, e, "division by zero: %s %s 0", x, op)
			}
			q, m := new(big.Int).QuoRem(x, y, new(big.Int))
			if op == "/" {
				return q
			}
			return m
		}
	case float64:
		y := b.(float64)
		switch op {
		case "+":
			return x + y
		case "-":
			return x - y
		case "*":
			return x * y
		case "/":
			return x / y
		case "%":
			return math.Mod(x, y)
		}
	case Dec:
		y := b.(Dec)
		switch op {
		case "+", "-":
			p, q, s := decAlign(x, y)
			r := new(big.Int)
			if op == "+" {
				r.Add(p, q)
			} else {
				r.Sub(p, q)
			}
			return in.decCheck(Dec{Unscaled: r, Scale: s}, n, e)
		case "*":
			return in.decCheck(Dec{Unscaled: new(big.Int).Mul(x.Unscaled, y.Unscaled), Scale: x.Scale + y.Scale}, n, e)
		}
	case string:
		if op == "+" {
			return x + b.(string)
		}
	case *List:
		if op == "+" {
			y := b.(*List)
			l := &List{Elems: make([]Value, 0, len(x.Elems)+len(y.Elems))}
			l.Elems = append(append(l.Elems, x.Elems...), y.Elems...)
			return l
		}
	}
	in.fail("E901", n, e, "operator %s cannot apply to %s and %s", op, Literal(a), Literal(b))
	return nil
}

func less(a, b Value) bool {
	if f, ok := a.(float64); ok {
		return f < b.(float64) // IEEE: comparisons with NaN are false
	}
	return Compare(a, b) < 0
}

func (in *Interp) decCheck(d Dec, n ast.Node, e *env) Dec {
	if decDigits(d.Unscaled) > DecMaxDigits {
		in.fail("E611", n, e, "Dec overflow: %s has more than %d significant digits", d, DecMaxDigits)
	}
	return d
}

func (in *Interp) intOp(op string, x, y int64, n ast.Node, e *env) Value {
	switch op {
	case "+":
		r := x + y
		if (x > 0 && y > 0 && r < 0) || (x < 0 && y < 0 && r >= 0) {
			in.fail("E611", n, e, "Int overflow: %d+%d", x, y)
		}
		return r
	case "-":
		r := x - y
		if (x >= 0 && y < 0 && r < 0) || (x < 0 && y > 0 && r >= 0) {
			in.fail("E611", n, e, "Int overflow: %d-%d", x, y)
		}
		return r
	case "*":
		r, ok := mulInt(x, y)
		if !ok {
			in.fail("E611", n, e, "Int overflow: %d*%d", x, y)
		}
		return r
	case "/", "%":
		if y == 0 {
			in.fail("E612", n, e, "division by zero: %d%s0", x, op)
		}
		if x == math.MinInt64 && y == -1 {
			if op == "%" {
				return int64(0)
			}
			in.fail("E611", n, e, "Int overflow: %d/-1", x)
		}
		if op == "/" {
			return x / y
		}
		return x % y
	}
	in.fail("E901", n, e, "operator %s on Int", op)
	return nil
}

func mulInt(x, y int64) (int64, bool) {
	if x == 0 || y == 0 {
		return 0, true
	}
	r := x * y
	if r/y != x || (x == -1 && y == math.MinInt64) || (y == -1 && x == math.MinInt64) {
		return 0, false
	}
	return r, true
}
