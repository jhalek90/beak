package ir

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/types"
)

// Lower turns checked modules (without errors) into the IR, in the order given. It never
// panics on checker-accepted input; an unexpected shape gives an error.
func Lower(infos []*types.Info) (prog *Program, err error) {
	defer func() {
		if r := recover(); r != nil {
			prog, err = nil, fmt.Errorf("internal error in IR lowering: %v", r)
		}
	}()
	l := &lowerer{mods: map[string]*types.Info{}}
	for _, info := range infos {
		if info.File.AST != nil && info.File.AST.Module != nil {
			l.mods[info.File.AST.Module.Name] = info
		}
	}
	prog = &Program{}
	for _, info := range infos {
		f := info.File.AST
		if f == nil || f.Module == nil {
			continue
		}
		prog.Modules = append(prog.Modules, l.module(info))
	}
	return prog, nil
}

type lowerer struct {
	mods map[string]*types.Info
}

func srcOf(n ast.Node) Src {
	if n == nil {
		return Src{}
	}
	return Src{ID: ast.NodeBase(n).ID, Pos: n.Span().Start.String()}
}

func (l *lowerer) module(info *types.Info) *Module {
	f := info.File.AST
	m := &Module{Name: f.Module.Name, File: info.File.Name}
	if f.Module.Intent != nil {
		m.Intent = strText(f.Module.Intent.Text)
	}
	if nd := f.Module.Needs; nd != nil {
		m.Needs = []string{}
		if nd.None {
			m.Needs = append(m.Needs, "none")
		}
		for _, e := range nd.Effects {
			m.Needs = append(m.Needs, e.Name)
		}
	}
	for _, u := range f.Uses {
		m.Uses = append(m.Uses, u.Name)
	}
	ml := &modLower{l: l, info: info, mod: m.Name, fns: map[string]*ast.FnDecl{}, uses: map[string]bool{}}
	for _, u := range f.Uses {
		ml.uses[u.Name] = true
	}
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FnDecl); ok {
			ml.fns[fd.Name] = fd
		}
	}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.TypeDecl:
			if d.Alias != nil {
				continue
			}
			if td := ml.typeDef(d, d.Name); td != nil {
				m.Types = append(m.Types, td)
			}
		case *ast.EnumDecl:
			if td := ml.typeDef(d, d.Name); td != nil {
				m.Types = append(m.Types, td)
			}
		case *ast.FnDecl:
			m.Funcs = append(m.Funcs, ml.fn(d))
		case *ast.ExampleDecl:
			m.Tests = append(m.Tests, ml.test(d, nil, d.Name, d.Lines))
		case *ast.SpecDecl:
			m.Tests = append(m.Tests, ml.test(d, d.Forall, d.Name, d.Lines))
		}
	}
	return m
}

func strText(s *ast.StrLit) string {
	if s == nil {
		return ""
	}
	var b strings.Builder
	for _, p := range s.Parts {
		if p.X == nil {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

type modLower struct {
	l    *lowerer
	info *types.Info
	mod  string
	fns  map[string]*ast.FnDecl
	uses map[string]bool
}

func (ml *modLower) typeDef(n ast.Node, name string) *TypeDef {
	d := ml.info.Decl(name)
	if d == nil {
		return nil
	}
	td := &TypeDef{Src: srcOf(n), Name: d.Name, Params: append([]string{}, d.Params...), Enum: d.Enum}
	for _, f := range d.Fields {
		td.Fields = append(td.Fields, &Field{Name: f.Name, Type: Conv(f.Type)})
	}
	var cases []*ast.Case
	if ed, ok := n.(*ast.EnumDecl); ok {
		cases = ed.Cases
	}
	for i, c := range d.Cases {
		cd := &CaseDef{Name: c.Name, Index: c.Index}
		if i < len(cases) {
			cd.Src = srcOf(cases[i])
		}
		for _, f := range c.Fields {
			cd.Fields = append(cd.Fields, &Field{Name: f.Name, Type: Conv(f.Type)})
		}
		td.Cases = append(td.Cases, cd)
	}
	return td
}

// Conv converts a checked type to an IR type.
func Conv(t *types.Type) *Type {
	t = types.Resolved(t)
	if t == nil {
		return &Type{Kind: TUnit}
	}
	out := &Type{}
	switch t.Kind {
	case types.KInt:
		out.Kind = TInt
	case types.KBig:
		out.Kind = TBig
	case types.KFloat:
		out.Kind = TFloat
	case types.KDec:
		out.Kind = TDec
	case types.KStr:
		out.Kind = TStr
	case types.KBool:
		out.Kind = TBool
	case types.KUnit, types.KErr:
		out.Kind = TUnit
	case types.KNever:
		out.Kind = TNever
	case types.KList:
		out.Kind = TList
	case types.KMap:
		out.Kind = TMap
	case types.KChan:
		out.Kind = TChan
	case types.KTask:
		out.Kind = TTask
	case types.KFn:
		out.Kind = TFn
		out.Effects = append([]string{}, t.Effects...)
		out.Ret = Conv(t.Ret)
	case types.KNamed:
		out.Kind = TNamed
		out.Module = t.Decl.Module
		out.Name = t.Decl.Name
		out.Enum = t.Decl.Enum
	case types.KParam:
		out.Kind = TParam
		out.Name = t.Name
	default:
		out.Kind = TParam
		out.Name = "?"
	}
	for _, a := range t.Args {
		out.Args = append(out.Args, Conv(a))
	}
	for _, p := range t.Refine {
		out.Refine = append(out.Refine, convPred(p))
	}
	return out
}

func convPred(p *types.Pred) *Pred {
	q := &Pred{Op: p.Op, Text: p.Text}
	switch p.Kind {
	case ast.PredCmp:
		q.Kind = PCmp
	case ast.PredRange:
		q.Kind = PRange
	case ast.PredLenCmp:
		q.Kind = PLenCmp
	case ast.PredLenRange:
		q.Kind = PLenRange
	case ast.PredRe:
		q.Kind = PRe
		if p.Re != nil {
			s := p.Re.String()
			s = strings.TrimPrefix(s, "^(?:")
			s = strings.TrimSuffix(s, ")$")
			q.Re = s
		}
	}
	if p.Lo != nil {
		q.Lo = p.Lo.RatString()
	}
	if p.Hi != nil {
		q.Hi = p.Hi.RatString()
	}
	return q
}

// ---- functions and tests ----

type bind struct {
	name    string // the IR name (renamed when it shadows)
	typ     *Type
	inLoop  bool
	lamSize int // the lambda depth where it was bound
}

type scope struct {
	up     *scope
	names  map[string]*bind
	inLoop bool
	lam    int // lambda depth
}

type lamCtx struct {
	caps  []*Capture
	seen  map[string]bool
	scope *scope
}

// fnLower lowers one function, example or spec; lambdas inside share it.
type fnLower struct {
	ml    *modLower
	sc    *scope
	lams  []*lamCtx
	used  map[string]bool
	temps int
	out   *[]Stmt
}

func (ml *modLower) newFn() *fnLower {
	f := &fnLower{ml: ml, used: map[string]bool{}}
	f.sc = &scope{names: map[string]*bind{}}
	return f
}

func (f *fnLower) push(loop bool) {
	f.sc = &scope{up: f.sc, names: map[string]*bind{}, inLoop: f.sc.inLoop || loop, lam: len(f.lams)}
}

func (f *fnLower) pop() { f.sc = f.sc.up }

// declare binds a source name and gives its IR name: a name that shadows a visible one (or was
// used before in this function) gets a numbered suffix, so targets with one scope per function
// keep Beak's block scoping.
func (f *fnLower) declare(name string, t *Type) string {
	irName := name
	if f.used[name] || f.visible(name) {
		for i := 2; ; i++ {
			c := name + "_" + strconv.Itoa(i)
			if !f.used[c] {
				irName = c
				break
			}
		}
	}
	f.used[irName] = true
	f.sc.names[name] = &bind{name: irName, typ: t, inLoop: f.sc.inLoop, lamSize: len(f.lams)}
	return irName
}

func (f *fnLower) visible(name string) bool {
	for s := f.sc; s != nil; s = s.up {
		if _, ok := s.names[name]; ok {
			return true
		}
	}
	return false
}

func (f *fnLower) lookup(name string) *bind {
	for s := f.sc; s != nil; s = s.up {
		if b, ok := s.names[name]; ok {
			for i := b.lamSize; i < len(f.lams); i++ {
				lc := f.lams[i]
				if !lc.seen[b.name] {
					lc.seen[b.name] = true
					lc.caps = append(lc.caps, &Capture{Name: b.name, Type: b.typ, PerIter: b.inLoop})
				}
			}
			return b
		}
	}
	return nil
}

func (f *fnLower) temp() string {
	for {
		f.temps++
		n := "_t" + strconv.Itoa(f.temps)
		if !f.used[n] {
			f.used[n] = true
			return n
		}
	}
}

func (f *fnLower) emit(s ...Stmt) { *f.out = append(*f.out, s...) }

// collect lowers with a fresh statement buffer.
func (f *fnLower) collect(fn func()) []Stmt {
	saved := f.out
	var buf []Stmt
	f.out = &buf
	fn()
	f.out = saved
	return buf
}

func (ml *modLower) fn(d *ast.FnDecl) *Func {
	f := ml.newFn()
	sig := ml.info.Func(d.Name)
	out := &Func{Src: srcOf(d), Name: d.Name, TParams: append([]string{}, d.TParams...)}
	if d.Intent != nil {
		out.Intent = strText(d.Intent.Text)
	}
	if d.Effects != nil {
		for _, e := range d.Effects.List {
			out.Effects = append(out.Effects, e.Name)
		}
	}
	ret := &Type{Kind: TUnit}
	if sig != nil {
		ret = Conv(sig.Ret)
	}
	out.Ret = ret
	for i, p := range d.Params {
		t := &Type{Kind: TUnit}
		if sig != nil && i < len(sig.Params) {
			t = Conv(sig.Params[i])
		}
		out.Params = append(out.Params, &Param{Name: f.declare(p.Name, t), Type: t})
	}
	for _, r := range d.Req {
		out.Req = append(out.Req, f.contract(r, "E613"))
	}
	if len(d.Ens) > 0 {
		f.push(false)
		rt := ret
		if ret.Kind == TNamed && ret.Module == "" && (ret.Name == "Opt" || ret.Name == "Result") && len(ret.Args) > 0 {
			out.EnsUnwrap = true
			rt = ret.Args[0]
		}
		f.sc.names["result"] = &bind{name: "result", typ: rt}
		f.used["result"] = true
		for _, e := range d.Ens {
			out.Ens = append(out.Ens, f.contract(e, "E614"))
		}
		f.pop()
	}
	sk := sink{kind: sinkReturn}
	if ret.Kind == TUnit {
		sk = sink{kind: sinkDrop}
	}
	out.Body = f.collect(func() { f.block(d.Body.Stmts, sk, false) })
	return out
}

func (f *fnLower) contract(c *ast.Contract, code string) *Contract {
	k := &Contract{Src: srcOf(c), Code: code, Text: f.ml.source(c.Cond)}
	k.Pre = f.collect(func() { k.Cond = f.expr(c.Cond) })
	return k
}

func (ml *modLower) source(n ast.Node) string {
	src := ml.info.File.Src
	sp := n.Span()
	if sp.Start.Off >= 0 && sp.End <= len(src) && sp.Start.Off < sp.End {
		return src[sp.Start.Off:sp.End]
	}
	return ""
}

func (ml *modLower) test(n ast.Node, forall []*ast.Param, name *ast.StrLit, lines []ast.Stmt) *Test {
	f := ml.newFn()
	t := &Test{Src: srcOf(n), Spec: forall != nil, Name: strText(name)}
	if sd, ok := n.(*ast.SpecDecl); ok {
		for _, g := range ml.info.Generators {
			if g.Spec == sd {
				ty := Conv(g.Type)
				t.Forall = append(t.Forall, &Param{Name: f.declare(g.Param.Name, ty), Type: ty})
			}
		}
	}
	t.Body = f.collect(func() {
		for _, s := range lines {
			f.stmt(s, sink{kind: sinkDrop})
		}
	})
	return t
}

// ---- statements ----

type sinkKind uint8

const (
	sinkDrop   sinkKind = iota // the value is not used
	sinkReturn                 // return the value
	sinkAssign                 // assign the value to a temporary
)

type sink struct {
	kind sinkKind
	name string
	typ  *Type
}

func (f *fnLower) block(ss []ast.Stmt, sk sink, scoped bool) {
	if scoped {
		f.push(false)
		defer f.pop()
	}
	if len(ss) == 0 {
		f.finish(&Lit{T: &Type{Kind: TUnit}, Value: "()"}, sk, Src{})
		return
	}
	for i, s := range ss {
		if i < len(ss)-1 {
			f.stmt(s, sink{kind: sinkDrop})
		} else {
			f.stmt(s, sk)
		}
	}
}

// finish delivers a value to its sink.
func (f *fnLower) finish(e Expr, sk sink, src Src) {
	switch sk.kind {
	case sinkReturn:
		if t := e.TypeOf(); t != nil && t.Kind == TUnit {
			if !atom(e) {
				f.emit(&Eval{Src: src, X: e})
			}
			f.emit(&Return{Src: src})
			return
		}
		f.emit(&Return{Src: src, Value: e})
	case sinkAssign:
		f.emit(&Assign{Src: src, Name: sk.name, Value: e})
	default:
		if !atom(e) {
			f.emit(&Eval{Src: src, X: e})
		}
	}
}

func atom(e Expr) bool {
	switch e.(type) {
	case *Lit, *Local, *FuncRef, *PreludeRef:
		return true
	}
	return false
}

func terminates(s ast.Stmt) bool {
	switch s.(type) {
	case *ast.Return, *ast.Break, *ast.Continue:
		return true
	}
	return false
}

func (f *fnLower) stmt(s ast.Stmt, sk sink) {
	src := srcOf(s)
	switch s := s.(type) {
	case *ast.Let:
		v := f.expr(s.Value)
		if s.Name == "_" {
			f.finish(v, sink{kind: sinkDrop}, src)
		} else {
			t := v.TypeOf()
			f.emit(&Let{Src: src, Name: f.declare(s.Name, t), Type: t, Value: v})
		}
		f.unitTail(sk, src)
	case *ast.Var:
		v := f.expr(s.Value)
		t := v.TypeOf()
		f.emit(&Let{Src: src, Name: f.declare(s.Name, t), Type: t, Value: v, Mutable: true})
		f.unitTail(sk, src)
	case *ast.Assign:
		v := f.expr(s.Value)
		name := s.Name
		if b := f.lookup(s.Name); b != nil {
			name = b.name
		}
		f.emit(&Assign{Src: src, Name: name, Value: v})
		f.unitTail(sk, src)
	case *ast.ExprStmt:
		switch x := s.X.(type) {
		case *ast.If:
			if !x.Inline {
				f.ifBlock(x, sk)
				return
			}
		case *ast.Match:
			if !x.Inline {
				f.match(x, sk)
				return
			}
		}
		f.finish(f.expr(s.X), sk, src)
	case *ast.Block:
		f.block(s.Stmts, sk, true)
	case *ast.For:
		f.forStmt(s)
		f.unitTail(sk, src)
	case *ast.While:
		w := &While{Src: src}
		w.Pre = f.collect(func() { w.Cond = f.expr(s.Cond) })
		w.Body = f.collect(func() { f.loopBody(s.Body.Stmts) })
		f.emit(w)
		f.unitTail(sk, src)
	case *ast.Select:
		// a select delivers the value of the arm that ran, like a match
		f.selectStmt(s, sk)
	case *ast.Return:
		r := &Return{Src: src}
		if s.Value != nil {
			r.Value = f.expr(s.Value)
			if t := r.Value.TypeOf(); t != nil && t.Kind == TUnit && atom(r.Value) {
				r.Value = nil
			}
		}
		f.emit(r)
	case *ast.Break:
		f.emit(&Break{Src: src})
	case *ast.Continue:
		f.emit(&Continue{Src: src})
	case *ast.Given:
		v := f.expr(s.Value)
		t := v.TypeOf()
		fake := ""
		if t.Kind == TNamed && t.Module == "" && t.Name == "Fake" && effectModules[s.Name] {
			fake = s.Name
		}
		f.emit(&Let{Src: src, Name: f.declare(s.Name, t), Type: t, Value: v, Given: true, Fake: fake})
	case *ast.Expect:
		e := &Expect{Src: src, Text: f.ml.source(s.Cond)}
		if b, ok := unparen(s.Cond).(*ast.Binary); ok && b.Op == "==" {
			xs := f.seq([]ast.Expr{b.X, b.Y})
			e.Got, e.Want = xs[0], xs[1]
		} else {
			e.Cond = f.expr(s.Cond)
		}
		f.emit(e)
	default:
		panic(fmt.Sprintf("statement %T cannot be lowered", s))
	}
}

var effectModules = map[string]bool{"db": true, "clock": true, "random": true, "env": true,
	"fs": true, "log": true, "http": true, "task": true}

func unparen(x ast.Expr) ast.Expr {
	for {
		p, ok := x.(*ast.Paren)
		if !ok {
			return x
		}
		x = p.X
	}
}

// unitTail delivers Unit after a statement without a value when it ends a block whose value
// is used.
func (f *fnLower) unitTail(sk sink, src Src) {
	switch sk.kind {
	case sinkReturn:
		f.emit(&Return{Src: src})
	case sinkAssign:
		f.emit(&Assign{Src: src, Name: sk.name, Value: &Lit{T: &Type{Kind: TUnit}, Value: "()"}})
	}
}

func (f *fnLower) loopBody(ss []ast.Stmt) {
	f.push(true)
	for _, s := range ss {
		f.stmt(s, sink{kind: sinkDrop})
		if terminates(s) {
			break
		}
	}
	f.pop()
}

func (f *fnLower) forStmt(s *ast.For) {
	fr := &For{Src: srcOf(s)}
	fr.Iter = f.expr(s.Iter)
	it := fr.Iter.TypeOf()
	f.push(true)
	switch it.Kind {
	case TMap:
		fr.Kind = ForMap
		fr.Types = []*Type{it.Args[0], it.Args[1]}
	case TChan:
		fr.Kind = ForChan
		fr.Types = []*Type{it.Args[0]}
	default:
		fr.Kind = ForList
		if len(it.Args) > 0 {
			fr.Types = []*Type{it.Args[0]}
		}
	}
	for i, n := range s.Names {
		var t *Type
		if i < len(fr.Types) {
			t = fr.Types[i]
		}
		if n == "_" {
			fr.Names = append(fr.Names, "_")
			continue
		}
		fr.Names = append(fr.Names, f.declare(n, t))
	}
	if len(fr.Types) > len(fr.Names) {
		fr.Types = fr.Types[:len(fr.Names)]
	}
	fr.Body = f.collect(func() {
		for _, st := range s.Body.Stmts {
			f.stmt(st, sink{kind: sinkDrop})
			if terminates(st) {
				break
			}
		}
	})
	f.pop()
	f.emit(fr)
}

func (f *fnLower) selectStmt(s *ast.Select, sk sink) {
	sel := &Select{Src: srcOf(s)}
	for _, a := range s.Arms {
		arm := &SelArm{Src: srcOf(a), Else: a.Else}
		if !a.Else {
			arm.Chan = f.expr(a.Chan)
			if ct := arm.Chan.TypeOf(); ct.Kind == TChan && len(ct.Args) > 0 {
				// the arm binds what recv gives: Some(v), or None once the channel is closed
				arm.Type = &Type{Kind: TNamed, Name: "Opt", Enum: true, Args: []*Type{ct.Args[0]}}
			}
		}
		f.push(false)
		if !a.Else && a.Name != "" && a.Name != "_" {
			arm.Name = f.declare(a.Name, arm.Type)
		} else if !a.Else {
			arm.Name = "_"
		}
		arm.Body = f.collect(func() {
			if a.Body != nil {
				f.block(a.Body.Stmts, sk, false)
			} else if a.Value != nil {
				f.finish(f.expr(a.Value), sk, arm.Src)
			} else {
				f.unitTail(sk, arm.Src)
			}
		})
		f.pop()
		sel.Arms = append(sel.Arms, arm)
	}
	f.emit(sel)
}

func (f *fnLower) ifBlock(x *ast.If, sk sink) {
	var lower func(i int) []Stmt
	lower = func(i int) []Stmt {
		return f.collect(func() {
			if i == len(x.Branches) {
				if x.Else != nil {
					f.block(x.Else.Stmts, sk, true)
				} else {
					f.unitTail(sk, srcOf(x))
				}
				return
			}
			br := x.Branches[i]
			st := &If{Src: srcOf(br)}
			st.Cond = f.expr(br.Cond)
			st.Then = f.collect(func() { f.block(br.Body.Stmts, sk, true) })
			st.Else = lower(i + 1)
			f.emit(st)
		})
	}
	f.emit(lower(0)...)
}

func (f *fnLower) match(x *ast.Match, sk sink) {
	m := &Match{Src: srcOf(x)}
	m.Subjects = f.seq(x.Subjects)
	for _, a := range x.Arms {
		arm := &Arm{Src: srcOf(a)}
		f.push(false)
		for i, p := range a.Patterns {
			var t *Type
			if i < len(m.Subjects) {
				t = m.Subjects[i].TypeOf()
			}
			arm.Patterns = append(arm.Patterns, f.pattern(p, t))
		}
		if a.Guard != nil {
			arm.GuardPre = f.collect(func() { arm.Guard = f.expr(a.Guard) })
		}
		arm.Body = f.collect(func() {
			if a.Body != nil {
				f.block(a.Body.Stmts, sk, true)
			} else {
				f.finish(f.expr(a.Value), sk, arm.Src)
			}
		})
		f.pop()
		m.Arms = append(m.Arms, arm)
		if a.Guard == nil && irrefutable(arm.Patterns) {
			break // later arms can never run
		}
	}
	f.emit(m)
}

func irrefutable(ps []Pattern) bool {
	for _, p := range ps {
		switch p.(type) {
		case *PWild, *PBind:
		default:
			return false
		}
	}
	return true
}

func (f *fnLower) pattern(p ast.Pattern, t *Type) Pattern {
	switch p := p.(type) {
	case *ast.WildPat:
		return &PWild{}
	case *ast.BindPat:
		if p.Name == "_" {
			return &PWild{}
		}
		return &PBind{Name: f.declare(p.Name, t), Type: t}
	case *ast.LitPat:
		lit, ok := f.expr(p.Lit).(*Lit)
		if !ok {
			panic("literal pattern is not a literal")
		}
		if p.Neg {
			lit = &Lit{T: lit.T, Value: negLit(lit.Value)}
		}
		return &PLit{Lit: lit}
	case *ast.CasePat:
		pc := &PCase{Type: t, Case: p.Name}
		var fields []*Type
		if t != nil && t.Kind == TNamed {
			fields = f.ml.caseFieldTypes(t, p.Name)
		}
		for i, sp := range p.Args {
			var ft *Type
			if i < len(fields) {
				ft = fields[i]
			}
			pc.Args = append(pc.Args, f.pattern(sp, ft))
		}
		return pc
	}
	panic(fmt.Sprintf("pattern %T cannot be lowered", p))
}

func negLit(v string) string {
	if strings.HasPrefix(v, "-") {
		return v[1:]
	}
	if v == "Inf" {
		return "-Inf"
	}
	return "-" + v
}

// declOf finds the checked declaration of a named IR type.
func (ml *modLower) declOf(t *Type) *types.TypeDecl {
	if t.Module == "" {
		return types.PreludeType(t.Name)
	}
	if info := ml.l.mods[t.Module]; info != nil {
		return info.Decl(t.Name)
	}
	return nil
}

func (ml *modLower) substArgs(d *types.TypeDecl, t *Type) map[string]*Type {
	m := map[string]*Type{}
	for i, p := range d.Params {
		if i < len(t.Args) {
			m[p] = t.Args[i]
		}
	}
	return m
}

// caseFieldTypes gives the payload types of a case of the enum t, with t's type arguments.
func (ml *modLower) caseFieldTypes(t *Type, name string) []*Type {
	d := ml.declOf(t)
	if d == nil {
		return nil
	}
	c := d.CaseNamed(name)
	if c == nil {
		return nil
	}
	args := ml.substArgs(d, t)
	var out []*Type
	for _, fi := range c.Fields {
		out = append(out, substIR(Conv(fi.Type), args))
	}
	return out
}

// fieldType gives the type of field name of a record (or of every case of an enum).
func (ml *modLower) fieldType(t *Type, name string) *Type {
	if t == nil || t.Kind != TNamed {
		return &Type{Kind: TParam, Name: "?"}
	}
	d := ml.declOf(t)
	if d == nil {
		return &Type{Kind: TParam, Name: "?"}
	}
	args := ml.substArgs(d, t)
	for _, fi := range d.Fields {
		if fi.Name == name {
			return substIR(Conv(fi.Type), args)
		}
	}
	for _, c := range d.Cases {
		for _, fi := range c.Fields {
			if fi.Name == name {
				return substIR(Conv(fi.Type), args)
			}
		}
	}
	return &Type{Kind: TParam, Name: "?"}
}

func substIR(t *Type, m map[string]*Type) *Type {
	if t == nil {
		return nil
	}
	if t.Kind == TParam {
		if r, ok := m[t.Name]; ok {
			if len(t.Refine) == 0 {
				return r
			}
			c := *r
			c.Refine = append(append([]*Pred{}, r.Refine...), t.Refine...)
			return &c
		}
		return t
	}
	if len(t.Args) == 0 && t.Ret == nil {
		return t
	}
	c := *t
	c.Args = make([]*Type, len(t.Args))
	for i, a := range t.Args {
		c.Args[i] = substIR(a, m)
	}
	c.Ret = substIR(t.Ret, m)
	return &c
}

// ---- expressions ----

func (f *fnLower) typeOf(x ast.Expr) *Type {
	if t := f.ml.info.Types[x]; t != nil {
		return Conv(t)
	}
	return &Type{Kind: TUnit}
}

// expr lowers an expression; statements it needs go to f.out first.
func (f *fnLower) expr(x ast.Expr) Expr {
	e := f.expr1(x)
	if t, ok := f.ml.info.Checks[x]; ok {
		e = &Check{Src: srcOf(x), X: e, Want: Conv(t)}
	}
	return e
}

func stable(e Expr) bool {
	switch e.(type) {
	case *Lit, *Local, *FuncRef, *PreludeRef:
		return true
	}
	return false
}

// seq lowers expressions evaluated left to right; when a later one needs statements, earlier
// values are kept in temporaries first so the order of effects and traps is unchanged.
func (f *fnLower) seq(xs []ast.Expr) []Expr {
	bufs := make([][]Stmt, len(xs))
	es := make([]Expr, len(xs))
	last := -1
	for i, x := range xs {
		i, x := i, x
		bufs[i] = f.collect(func() { es[i] = f.expr(x) })
		if len(bufs[i]) > 0 {
			last = i
		}
	}
	for i := range xs {
		f.emit(bufs[i]...)
		if i < last && !stable(es[i]) {
			es[i] = f.spill(es[i])
		}
	}
	return es
}

func (f *fnLower) spill(e Expr) Expr {
	n := f.temp()
	f.emit(&Let{Name: n, Type: e.TypeOf(), Value: e})
	return &Local{T: e.TypeOf(), Name: n}
}

func (f *fnLower) expr1(x ast.Expr) Expr {
	switch x := x.(type) {
	case *ast.Paren:
		return f.expr(x.X)
	case *ast.Ident:
		return f.ident(x)
	case *ast.BasicLit:
		return f.lit(x)
	case *ast.StrLit:
		if len(x.Parts) == 0 {
			return &Lit{T: &Type{Kind: TStr}, Value: ""}
		}
		if len(x.Parts) == 1 && x.Parts[0].X == nil {
			return &Lit{T: &Type{Kind: TStr}, Value: x.Parts[0].Text}
		}
		var asts []ast.Expr
		for _, p := range x.Parts {
			if p.X != nil {
				asts = append(asts, p.X)
			}
		}
		vals := f.seq(asts)
		fm := &Format{}
		k := 0
		for _, p := range x.Parts {
			if p.X != nil {
				fm.Parts = append(fm.Parts, vals[k])
				k++
			} else if p.Text != "" {
				fm.Parts = append(fm.Parts, &Lit{T: &Type{Kind: TStr}, Value: p.Text})
			}
		}
		return fm
	case *ast.Unary:
		v := f.expr(x.X)
		t := f.typeOf(x)
		if x.Op == "not" {
			return &Unary{Src: srcOf(x), T: t, Op: "not", X: v}
		}
		if l, ok := v.(*Lit); ok && t.Kind != TInt {
			return &Lit{T: l.T, Value: negLit(l.Value)}
		}
		u := &Unary{Src: srcOf(x), T: t, Op: "neg", X: v}
		if t.Kind == TInt {
			u.Traps = []string{"E611"}
		}
		return u
	case *ast.Binary:
		return f.binary(x)
	case *ast.Is:
		v := f.expr(x.X)
		return &IsCase{X: v, Enum: v.TypeOf(), Case: x.Case}
	case *ast.Pipe:
		args := append([]ast.Expr{x.X}, x.Args...)
		var t *Type
		if !x.Try {
			t = f.typeOf(x)
		}
		call := f.callNamed(x, x.Module, x.Func, args, t)
		if x.Try {
			return f.try(call, srcOf(x))
		}
		return call
	case *ast.Call:
		return f.call(x)
	case *ast.Selector:
		if id, ok := x.X.(*ast.Ident); ok && f.lookup(id.Name) == nil && f.ml.uses[id.Name] {
			return &FuncRef{T: f.typeOf(x), Module: id.Name, Name: x.Name}
		}
		v := f.expr(x.X)
		vt := v.TypeOf()
		if x.Name == "name" && vt.Kind == TNamed && vt.Enum {
			if ft := f.ml.fieldType(vt, "name"); ft.Kind == TParam && ft.Name == "?" {
				return &CaseName{X: v}
			}
		}
		return &GetField{T: f.typeOf(x), X: v, Name: x.Name}
	case *ast.Try:
		v := f.expr(x.X)
		return f.try(v, srcOf(x))
	case *ast.ListLit:
		return &ListLit{T: f.typeOf(x), Elems: f.seq(x.Elems)}
	case *ast.MapLit:
		var xs []ast.Expr
		for _, en := range x.Entries {
			xs = append(xs, en.Key, en.Value)
		}
		vs := f.seq(xs)
		m := &MapLit{T: f.typeOf(x)}
		for i := 0; i+1 < len(vs); i += 2 {
			m.Keys = append(m.Keys, vs[i])
			m.Vals = append(m.Vals, vs[i+1])
		}
		return m
	case *ast.Shorthand:
		t := f.typeOf(x)
		var pt *Type = &Type{Kind: TParam, Name: "?"}
		if t.Kind == TFn && len(t.Args) > 0 {
			pt = t.Args[0]
		}
		f.push(false)
		p := f.declare("it", pt)
		f.pop()
		var e Expr = &Local{T: pt, Name: p}
		for _, name := range x.Path {
			e = &GetField{T: f.ml.fieldType(e.TypeOf(), name), X: e, Name: name}
		}
		return &Lambda{Src: srcOf(x), T: t, Params: []*Param{{Name: p, Type: pt}}, Body: []Stmt{&Return{Value: e}}}
	case *ast.RecordLit:
		t := f.typeOf(x)
		var xs []ast.Expr
		var names []string
		for _, fi := range x.Fields {
			names = append(names, fi.Name)
			if fi.Value == nil {
				xs = append(xs, &ast.Ident{Base: fi.Base, Name: fi.Name})
			} else {
				xs = append(xs, fi.Value)
			}
		}
		return &RecordLit{T: t, Names: names, Fields: f.seq(xs)}
	case *ast.Table:
		t := f.typeOf(x)
		var et *Type = &Type{Kind: TParam, Name: "?"}
		if t.Kind == TList && len(t.Args) > 0 {
			et = t.Args[0]
		}
		var xs []ast.Expr
		for _, row := range x.Rows {
			xs = append(xs, row.Values...)
		}
		vs := f.seq(xs)
		l := &ListLit{T: t}
		k := 0
		for _, row := range x.Rows {
			r := &RecordLit{T: et, Names: append([]string{}, x.Cols...)}
			r.Fields = vs[k : k+len(row.Values)]
			k += len(row.Values)
			l.Elems = append(l.Elems, r)
		}
		return l
	case *ast.CaseLit:
		return &CaseLit{T: f.typeOf(x), Case: x.Name, Args: f.seq(x.Args)}
	case *ast.AllCases:
		t := f.typeOf(x)
		l := &ListLit{T: t}
		if t.Kind == TList && len(t.Args) > 0 {
			if d := f.ml.declOf(t.Args[0]); d != nil {
				for _, c := range d.Cases {
					l.Elems = append(l.Elems, &CaseLit{T: t.Args[0], Case: c.Name})
				}
			}
		}
		return l
	case *ast.Lambda:
		return f.lambda(x)
	case *ast.If:
		t := f.typeOf(x)
		if x.Inline {
			c := f.expr(x.Cond)
			var th, el Expr
			b1 := f.collect(func() { th = f.expr(x.ThenX) })
			b2 := f.collect(func() { el = f.expr(x.ElseX) })
			if len(b1) == 0 && len(b2) == 0 {
				return &Cond{T: t, C: c, Th: th, El: el}
			}
			n := f.temp()
			f.emit(&Let{Name: n, Type: t})
			f.emit(&If{Cond: c, Then: append(b1, &Assign{Name: n, Value: th}), Else: append(b2, &Assign{Name: n, Value: el})})
			return &Local{T: t, Name: n}
		}
		n := f.temp()
		f.emit(&Let{Name: n, Type: t})
		f.ifBlock(x, sink{kind: sinkAssign, name: n, typ: t})
		return &Local{T: t, Name: n}
	case *ast.Match:
		t := f.typeOf(x)
		n := f.temp()
		f.emit(&Let{Name: n, Type: t})
		f.match(x, sink{kind: sinkAssign, name: n, typ: t})
		return &Local{T: t, Name: n}
	case *ast.Spawn:
		c, ok := x.Call.(*ast.Call)
		if !ok {
			panic("spawn without a call")
		}
		sp := &Spawn{Src: srcOf(x), T: f.typeOf(x)}
		var fnx Expr
		if id, ok := c.Fn.(*ast.Ident); ok && f.lookup(id.Name) == nil {
			fnx = &FuncRef{T: f.typeOf(c.Fn), Name: id.Name}
			sp.Args = f.seq(c.Args)
		} else {
			xs := f.seq(append([]ast.Expr{c.Fn}, c.Args...))
			fnx, sp.Args = xs[0], xs[1:]
		}
		sp.Fn = fnx
		return sp
	}
	panic(fmt.Sprintf("expression %T cannot be lowered", x))
}

func (f *fnLower) ident(x *ast.Ident) Expr {
	if b := f.lookup(x.Name); b != nil {
		t := f.typeOf(x)
		if b.typ != nil && (t.Kind == TUnit && b.typ.Kind != TUnit) {
			t = b.typ
		}
		return &Local{T: t, Name: b.name}
	}
	t := f.typeOf(x)
	if _, ok := f.ml.fns[x.Name]; ok {
		return &FuncRef{T: t, Name: x.Name}
	}
	var args []*Type
	if t.Kind == TFn {
		args = t.Args
	}
	op, _, _ := preludeOp(x.Name, args)
	return &PreludeRef{T: t, Op: op}
}

func (f *fnLower) lit(x *ast.BasicLit) Expr {
	raw := strings.ReplaceAll(x.Raw, "_", "")
	switch x.Kind {
	case ast.LitInt:
		v, ok := new(big.Int).SetString(raw, 0)
		if !ok {
			panic("bad Int literal " + x.Raw)
		}
		return &Lit{T: &Type{Kind: TInt}, Value: v.String()}
	case ast.LitBig:
		v, ok := new(big.Int).SetString(strings.TrimSuffix(raw, "n"), 0)
		if !ok {
			panic("bad Big literal " + x.Raw)
		}
		return &Lit{T: &Type{Kind: TBig}, Value: v.String()}
	case ast.LitFloat:
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil && !math.IsInf(v, 0) {
			panic("bad Float literal " + x.Raw)
		}
		return &Lit{T: &Type{Kind: TFloat}, Value: FloatLit(v)}
	case ast.LitDec:
		u, s, ok := ParseDec(raw)
		if !ok {
			panic("bad Dec literal " + x.Raw)
		}
		return &Lit{T: &Type{Kind: TDec}, Value: DecText(u, s)}
	case ast.LitBool:
		return &Lit{T: &Type{Kind: TBool}, Value: raw}
	}
	return &Lit{T: &Type{Kind: TUnit}, Value: "()"}
}

// FloatLit gives the canonical IR text of a Float: the shortest round-trip digits (Go 'g'
// form, with ".0" on integral values), NaN, Inf or -Inf.
func FloatLit(v float64) string {
	switch {
	case math.IsNaN(v):
		return "NaN"
	case math.IsInf(v, 1):
		return "Inf"
	case math.IsInf(v, -1):
		return "-Inf"
	}
	s := strconv.FormatFloat(v, 'g', -1, 64)
	if !strings.ContainsAny(s, ".e") {
		s += ".0"
	}
	return s
}

// ParseDec reads a Dec literal (12.50, 1e3, -3) into its unscaled value and scale.
func ParseDec(s string) (*big.Int, int, bool) {
	s = strings.TrimSuffix(strings.ReplaceAll(s, "_", ""), "d")
	exp := 0
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		e, err := strconv.Atoi(s[i+1:])
		if err != nil {
			return nil, 0, false
		}
		exp, s = e, s[:i]
	}
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimLeft(s, "+-")
	scale := 0
	if i := strings.IndexByte(s, '.'); i >= 0 {
		scale = len(s) - i - 1
		s = s[:i] + s[i+1:]
	}
	u, ok := new(big.Int).SetString(s, 10)
	if !ok || s == "" {
		return nil, 0, false
	}
	scale -= exp
	if scale < 0 {
		u.Mul(u, new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(-scale)), nil))
		scale = 0
	}
	if neg {
		u.Neg(u)
	}
	return u, scale, true
}

// DecText gives the text form of a Dec (12.50, -0.05, 3).
func DecText(u *big.Int, scale int) string {
	s := new(big.Int).Abs(u).String()
	if scale > 0 {
		if len(s) <= scale {
			s = strings.Repeat("0", scale-len(s)+1) + s
		}
		s = s[:len(s)-scale] + "." + s[len(s)-scale:]
	}
	if u.Sign() < 0 {
		s = "-" + s
	}
	return s
}

var binOps = map[string]string{"+": "add", "-": "sub", "*": "mul", "/": "div", "%": "rem",
	"==": "eq", "!=": "ne", "<": "lt", "<=": "le", ">": "gt", ">=": "ge", "in": "in"}

func (f *fnLower) binary(x *ast.Binary) Expr {
	t := f.typeOf(x)
	if x.Op == "and" || x.Op == "or" {
		a := f.expr(x.X)
		var b Expr
		buf := f.collect(func() { b = f.expr(x.Y) })
		if len(buf) == 0 {
			return &Binary{Src: srcOf(x), T: t, Op: x.Op, Operand: t, X: a, Y: b}
		}
		n := f.temp()
		f.emit(&Let{Name: n, Type: t, Value: a, Mutable: true})
		var c Expr = &Local{T: t, Name: n}
		if x.Op == "or" {
			c = &Unary{T: t, Op: "not", X: c}
		}
		f.emit(&If{Cond: c, Then: append(buf, &Assign{Name: n, Value: b})})
		return &Local{T: t, Name: n}
	}
	vs := f.seq([]ast.Expr{x.X, x.Y})
	op := binOps[x.Op]
	if op == "" {
		panic("unknown operator " + x.Op)
	}
	operand := vs[0].TypeOf()
	if op == "in" {
		operand = vs[1].TypeOf()
	}
	b := &Binary{Src: srcOf(x), T: t, Op: op, Operand: operand, X: vs[0], Y: vs[1]}
	switch operand.Kind {
	case TInt:
		switch op {
		case "add", "sub", "mul":
			b.Traps = []string{"E611"}
		case "div":
			b.Traps = []string{"E611", "E612"}
		case "rem":
			b.Traps = []string{"E612"}
		}
	case TBig:
		if op == "div" || op == "rem" {
			b.Traps = []string{"E612"}
		}
	case TDec:
		switch op {
		case "add", "sub", "mul":
			b.Traps = []string{"E611"}
		}
	}
	return b
}

// try lowers `x?`: keep x, return its None or Err from the function, else give the payload.
func (f *fnLower) try(v Expr, src Src) Expr {
	vt := v.TypeOf()
	if !stable(v) {
		v = f.spill(v)
	}
	var inner *Type = &Type{Kind: TParam, Name: "?"}
	if len(vt.Args) > 0 {
		inner = vt.Args[0]
	}
	if vt.Kind == TNamed && vt.Name == "Opt" {
		f.emit(&If{Src: src, Cond: &IsCase{X: v, Enum: vt, Case: "None"},
			Then: []Stmt{&Return{Src: src, Value: &CaseLit{T: vt, Case: "None"}}}})
	} else {
		var et *Type = &Type{Kind: TStr}
		if len(vt.Args) > 1 {
			et = vt.Args[1]
		}
		f.emit(&If{Src: src, Cond: &IsCase{X: v, Enum: vt, Case: "Err"},
			Then: []Stmt{&Return{Src: src, Value: &CaseLit{T: vt, Case: "Err", Args: []Expr{&GetField{T: et, X: v, Name: "error"}}}}}})
	}
	return &GetField{T: inner, X: v, Name: "value"}
}

func (f *fnLower) lambda(x *ast.Lambda) Expr {
	t := f.typeOf(x)
	lam := &Lambda{Src: srcOf(x), T: t}
	lc := &lamCtx{seen: map[string]bool{}}
	f.lams = append(f.lams, lc)
	f.push(false)
	f.sc.inLoop = false
	for i, p := range x.Params {
		var pt *Type = &Type{Kind: TParam, Name: "?"}
		if t.Kind == TFn && i < len(t.Args) {
			pt = t.Args[i]
		}
		name := p
		if name == "_" {
			name = "_" + strconv.Itoa(i+1)
			f.used[name] = false
		}
		lam.Params = append(lam.Params, &Param{Name: f.declare(name, pt), Type: pt})
	}
	sk := sink{kind: sinkReturn}
	lam.Body = f.collect(func() { f.finish(f.expr(x.Body), sk, srcOf(x.Body)) })
	f.pop()
	f.lams = f.lams[:len(f.lams)-1]
	lam.Captures = lc.caps
	return lam
}

func (f *fnLower) call(x *ast.Call) Expr {
	t := f.typeOf(x)
	switch fn := x.Fn.(type) {
	case *ast.Ident:
		if f.lookup(fn.Name) == nil {
			return f.callNamed(x, "", fn.Name, x.Args, t)
		}
	case *ast.Selector:
		if id, ok := fn.X.(*ast.Ident); ok && f.lookup(id.Name) == nil && (f.ml.uses[id.Name] || preludeModules[id.Name]) {
			return f.callNamed(x, id.Name, fn.Name, x.Args, t)
		}
	}
	xs := f.seq(append([]ast.Expr{x.Fn}, x.Args...))
	cv := &CallValue{Src: srcOf(x), T: t, Fn: xs[0], Args: xs[1:]}
	if ft := xs[0].TypeOf(); ft.Kind == TFn {
		cv.Effects = ft.Effects
	}
	return cv
}

var preludeModules = map[string]bool{"json": true, "http": true, "db": true, "clock": true,
	"random": true, "env": true, "fs": true, "log": true}

// callNamed calls a named function: a local function value, a function of this or a used
// module, or a prelude operation. t is the call's type (nil: take it from the signature).
func (f *fnLower) callNamed(at ast.Expr, module, name string, args []ast.Expr, t *Type) Expr {
	src := srcOf(at)
	if module == "" {
		if b := f.lookup(name); b != nil {
			vs := f.seq(args)
			fnv := &Local{T: b.typ, Name: b.name}
			cv := &CallValue{Src: src, T: t, Fn: fnv, Args: vs}
			if b.typ != nil && b.typ.Kind == TFn {
				cv.Effects = b.typ.Effects
				if t == nil {
					cv.T = b.typ.Ret
				}
			}
			return cv
		}
		if fd, ok := f.ml.fns[name]; ok {
			return f.direct(src, "", fd, f.ml.info, args, t)
		}
	} else if f.ml.uses[module] {
		if info := f.ml.l.mods[module]; info != nil {
			for _, d := range info.File.AST.Decls {
				if fd, ok := d.(*ast.FnDecl); ok && fd.Name == name {
					return f.direct(src, module, fd, info, args, t)
				}
			}
		}
	}
	full := name
	if module != "" {
		full = module + "." + name
	}
	vs := f.seq(args)
	var ats []*Type
	for _, v := range vs {
		ats = append(ats, v.TypeOf())
	}
	op, traps, effs := preludeOp(full, ats)
	p := &Prim{Src: src, T: t, Op: op, Args: vs, Traps: traps, Effects: effs}
	if p.T == nil {
		p.T = tryWrap(op, f.typeOf(at))
	}
	if full == "json.decode" && p.T.Kind == TNamed && len(p.T.Args) > 0 {
		p.TypeArg = p.T.Args[0]
	}
	return p
}

func (f *fnLower) direct(src Src, module string, fd *ast.FnDecl, info *types.Info, args []ast.Expr, t *Type) Expr {
	vs := f.seq(args)
	c := &Call{Src: src, T: t, Module: module, Name: fd.Name, Args: vs}
	if fd.Effects != nil {
		for _, e := range fd.Effects.List {
			c.Effects = append(c.Effects, e.Name)
		}
	}
	if c.T == nil {
		if sig := info.Func(fd.Name); sig != nil {
			c.T = Conv(sig.Ret)
		}
	}
	return c
}

// preludeOp resolves a prelude function and its argument types to an IR operation name, the
// traps it may raise and its effects (docs/ir.md section 5).
func preludeOp(name string, args []*Type) (string, []string, []string) {
	kind := func(i int) string {
		if i >= len(args) || args[i] == nil {
			return "?"
		}
		switch args[i].Kind {
		case TInt:
			return "int"
		case TBig:
			return "big"
		case TFloat:
			return "float"
		case TDec:
			return "dec"
		case TStr:
			return "str"
		case TList:
			return "list"
		case TMap:
			return "map"
		case TNamed:
			if args[i].Name == "Opt" {
				return "opt"
			}
			if args[i].Name == "Result" {
				return "result"
			}
		}
		return "?"
	}
	elem := func() string {
		if len(args) > 0 && args[0] != nil && args[0].Kind == TList && len(args[0].Args) > 0 {
			return kind2(args[0].Args[0])
		}
		return "?"
	}
	var traps []string
	op := name
	switch name {
	case "len", "filter", "map", "at", "slice", "find":
		op = name + "." + kind(0)
	case "min", "max":
		if len(args) == 2 {
			op = name + ".2"
		} else {
			op = name + ".list"
		}
	case "unwrap_or":
		op = name + "." + kind(0)
	case "sum":
		op = "sum." + elem()
		if op == "sum.int" || op == "sum.dec" {
			traps = []string{"E611"}
		}
	case "abs":
		op = "abs." + kind(0)
		if op == "abs.int" {
			traps = []string{"E611"}
		}
	case "pow":
		op = "pow." + kind(0)
		if op == "pow.int" || op == "pow.dec" {
			traps = []string{"E611"}
		}
	case "div":
		traps = []string{"E611", "E612"}
	case "int", "float", "dec", "big":
		op = name + "." + kind(0)
		switch op {
		case "int.float", "int.dec", "int.big", "dec.float", "dec.big", "big.float":
			traps = []string{"E617"}
		}
	}
	var effs []string
	switch name {
	case "db.has", "db.get":
		effs = []string{"db.read"}
	case "db.insert", "db.delete":
		effs = []string{"db.write"}
	case "clock.now":
		effs = []string{"clock"}
	case "random.int":
		effs = []string{"random"}
	case "env.get":
		effs = []string{"env"}
	case "fs.read":
		effs = []string{"fs.read"}
	case "fs.write":
		effs = []string{"fs.write"}
	case "log.info":
		effs = []string{"log"}
	case "http.get":
		effs = []string{"http"}
	case "chan", "send", "recv", "close", "wait":
		effs = []string{"task"}
	}
	return op, traps, effs
}

func kind2(t *Type) string {
	switch t.Kind {
	case TInt:
		return "int"
	case TBig:
		return "big"
	case TFloat:
		return "float"
	case TDec:
		return "dec"
	}
	return "?"
}

// tryWrap gives the type of a prelude call before `?` from the payload type after it.
func tryWrap(op string, after *Type) *Type {
	switch op {
	case "json.decode", "http.get", "db.has", "db.get", "db.insert", "db.delete", "fs.read", "fs.write":
		return &Type{Kind: TNamed, Name: "Result", Enum: true, Args: []*Type{after, {Kind: TStr}}}
	}
	return &Type{Kind: TNamed, Name: "Opt", Enum: true, Args: []*Type{after}}
}
