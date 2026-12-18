package golang

import (
	"strconv"
	"strings"

	"github.com/jhalek90/beak/internal/ir"
)

// writer emits the body of one function, example or spec. IR locals are unique per function, so
// Go's block scoping needs no renaming; locals that are never read get `_ = x` (Go rejects unused
// variables, Beak only warns).
type writer struct {
	mg    *modGen
	b     strings.Builder
	ind   int
	used  map[string]bool // locals read anywhere in the function
	temps *int
	alias map[string]string // pattern bindings inlined into a guard
	ret   []*ir.Type        // return type of the enclosing function or lambda (stack)
	mark  string            // the Beak location of the statement whose first line comes next
}

func newWriter(mg *modGen, ret *ir.Type) *writer {
	n := 0
	w := &writer{mg: mg, used: map[string]bool{}, temps: &n}
	if ret != nil {
		w.ret = []*ir.Type{ret}
	}
	return w
}

func (w *writer) line(s string) {
	if w.mark != "" {
		// a source-map marker after the statement's first line, removed after formatting
		m := " //@@" + strconv.Itoa(len(w.mg.marks))
		w.mg.marks = append(w.mg.marks, w.mark)
		w.mark = ""
		if i := strings.Index(s, "\n"); i >= 0 {
			s = s[:i] + m + s[i:]
		} else {
			s += m
		}
	}
	w.b.WriteString(strings.Repeat("\t", w.ind) + s + "\n")
}

// srcOf gives a statement's location for the source map: "line:col" and " #id" with a sidecar.
func srcOf(s ir.Stmt) ir.Src {
	switch s := s.(type) {
	case *ir.Let:
		return s.Src
	case *ir.Assign:
		return s.Src
	case *ir.Eval:
		return s.Src
	case *ir.If:
		return s.Src
	case *ir.Match:
		return s.Src
	case *ir.For:
		return s.Src
	case *ir.While:
		return s.Src
	case *ir.Return:
		return s.Src
	case *ir.Expect:
		return s.Src
	case *ir.Select:
		return s.Src
	}
	return ir.Src{}
}

func (w *writer) temp(prefix string) string {
	*w.temps++
	return "_" + prefix + strconv.Itoa(*w.temps)
}

// collect records every local read in stmts (and the contract code of a function).
func (w *writer) collect(ss []ir.Stmt, _ []*ir.Param) {
	walkStmts(ss, func(e ir.Expr) {
		if l, ok := e.(*ir.Local); ok {
			w.used[l.Name] = true
		}
		if l, ok := e.(*ir.Lambda); ok {
			for _, c := range l.Captures {
				w.used[c.Name] = true
			}
		}
	})
}

// ---- functions ----

func hasTask(effects []string) bool {
	for _, e := range effects {
		if e == "task" {
			return true
		}
	}
	return false
}

func (mg *modGen) fn(b *strings.Builder, f *ir.Func) {
	name := mg.n.fn[f.Name]
	doc := name + " is the Beak function " + f.Name + " (" + mg.where(f.Src) + ")"
	if f.Intent != "" {
		doc += ": " + f.Intent
	}
	if !strings.HasSuffix(doc, ".") {
		doc += "."
	}
	if len(f.Effects) > 0 {
		doc += " Effects: " + strings.Join(f.Effects, ", ") + "."
	}
	b.WriteString(comment(doc, ""))
	var ps []string
	for _, p := range f.Params {
		ps = append(ps, local(p.Name)+" "+mg.goType(p.Type))
	}
	ret := mg.goType(f.Ret)
	b.WriteString("func " + name + tparams(f.TParams) + "(" + strings.Join(ps, ", ") + ") " + ret + " {\n")
	w := newWriter(mg, f.Ret)
	w.ind = 1
	w.collect(f.Body, nil)
	contracts := !mg.g.cfg.NoContracts
	if contracts {
		for _, c := range f.Req {
			w.collect(c.Pre, nil)
			w.collect([]ir.Stmt{&ir.Eval{X: c.Cond}}, nil)
		}
		for _, c := range f.Ens {
			w.collect(c.Pre, nil)
			w.collect([]ir.Stmt{&ir.Eval{X: c.Cond}}, nil)
		}
		for _, c := range f.Req {
			w.contract(c, "req")
		}
	}
	task := hasTask(f.Effects)
	ens := contracts && len(f.Ens) > 0
	if !task && !ens {
		w.stmts(f.Body)
		w.end(f.Body)
		b.WriteString(w.b.String() + "}\n\n")
		return
	}
	rt := mg.rt()
	if task {
		w.line("frame := " + rt + "Enter()")
	}
	w.line("_r := func() " + ret + " {")
	w.ind++
	w.stmts(f.Body)
	w.end(f.Body)
	w.ind--
	w.line("}()")
	if task {
		w.line(rt + "Leave(frame)")
	}
	if ens {
		if f.EnsUnwrap {
			w.line("if _r.Ok {")
			w.ind++
			w.line("result := _r.Value")
		} else {
			w.line("{")
			w.ind++
			w.line("result := _r")
		}
		if !w.used["result"] {
			w.line("_ = result")
		}
		for _, c := range f.Ens {
			w.contract(c, "ens")
		}
		w.ind--
		w.line("}")
	}
	w.line("return _r")
	b.WriteString(w.b.String() + "}\n\n")
}

// end closes a body that Go does not see as terminating (a match whose last arm is guarded).
func (w *writer) end(ss []ir.Stmt) {
	if terminates(ss) {
		return
	}
	if len(w.ret) > 0 {
		if r := w.ret[len(w.ret)-1]; r == nil || r.Kind == ir.TUnit {
			w.line("return " + w.mg.rt() + "Unit{}")
			return
		}
	}
	w.line("panic(\"beak: unreachable\")")
}

func terminates(ss []ir.Stmt) bool {
	if len(ss) == 0 {
		return false
	}
	switch s := ss[len(ss)-1].(type) {
	case *ir.Return:
		return true
	case *ir.If:
		return s.Else != nil && terminates(s.Then) && terminates(s.Else)
	case *ir.Match:
		if len(s.Arms) == 0 || s.Arms[len(s.Arms)-1].Guard != nil {
			return false
		}
		for _, a := range s.Arms {
			if !terminates(a.Body) {
				return false
			}
		}
		return true
	case *ir.Select:
		if len(s.Arms) == 0 {
			return false
		}
		for _, a := range s.Arms {
			if !terminates(a.Body) {
				return false
			}
		}
		return true
	}
	return false
}

func (w *writer) contract(c *ir.Contract, kind string) {
	w.stmts(c.Pre)
	w.line("if !" + paren(w.expr(c.Cond)) + " {")
	w.line("\t" + w.mg.rt() + "Fail(" + quote(c.Code) + ", " + quote(w.mg.at(c.Src)) + ", " + quote(kind+" "+c.Text+" is false") + ")")
	w.line("}")
}

// ---- statements ----

func (w *writer) stmts(ss []ir.Stmt) {
	for _, s := range ss {
		w.stmt(s)
	}
}

func (w *writer) declare(name string, t *ir.Type, v ir.Expr, fake bool) {
	n := local(name)
	if name == "_" {
		if v != nil {
			w.line("_ = " + w.ctx(v))
		}
		return
	}
	if v == nil {
		w.line("var " + n + " " + w.mg.goType(t))
	} else if isIntLit(v) || t.Kind == ir.TNever {
		w.line("var " + n + " " + w.mg.goType(t) + " = " + w.ctx(v))
	} else {
		w.line(n + " := " + w.typed(v, t))
	}
	if !w.used[name] && !fake {
		w.line("_ = " + n)
	}
}

func isIntLit(e ir.Expr) bool {
	l, ok := e.(*ir.Lit)
	return ok && l.T.Kind == ir.TInt
}

func (w *writer) stmt(s ir.Stmt) {
	rt := w.mg.rt
	if src := srcOf(s); src.Pos != "" {
		w.mark = src.Pos
		if src.ID != "" {
			w.mark += " #" + src.ID
		}
	}
	switch s := s.(type) {
	case *ir.Let:
		w.declare(s.Name, s.Type, s.Value, s.Fake != "")
		if s.Fake != "" {
			w.line(rt() + "InstallFake(" + quote(s.Fake) + ", " + local(s.Name) + ")")
		}
	case *ir.Assign:
		w.line(local(s.Name) + " = " + w.ctx(s.Value))
	case *ir.Eval:
		x := w.expr(s.X)
		switch s.X.(type) {
		case *ir.Call, *ir.CallValue:
			w.line(x)
		case *ir.Prim:
			if strings.HasPrefix(x, "rt.") {
				w.line(x)
			} else {
				w.line("_ = " + x)
			}
		default:
			w.line("_ = " + x)
		}
	case *ir.If:
		w.ifStmt(s, "if ")
	case *ir.Match:
		w.match(s)
	case *ir.For:
		w.forStmt(s)
	case *ir.While:
		if len(s.Pre) == 0 {
			w.line("for " + bare(w.expr(s.Cond)) + " {")
		} else {
			w.line("for {")
			w.ind++
			w.stmts(s.Pre)
			w.line("if !" + paren(w.expr(s.Cond)) + " {")
			w.line("\tbreak")
			w.line("}")
			w.ind--
		}
		w.block(s.Body)
		w.line("}")
	case *ir.Return:
		if s.Value == nil {
			w.line("return " + rt() + "Unit{}")
		} else {
			w.line("return " + w.typedCtx(s.Value, w.ret[len(w.ret)-1]))
		}
	case *ir.Break:
		w.line("break")
	case *ir.Continue:
		w.line("continue")
	case *ir.Expect:
		at := quote(w.mg.at(s.Src))
		if s.Got != nil {
			w.line("t.ExpectEq(" + bare(w.expr(s.Got)) + ", " + bare(w.expr(s.Want)) + ", " + quote(s.Text) + ", " + at + ")")
		} else {
			w.line("t.Expect(" + bare(w.expr(s.Cond)) + ", " + quote(s.Text) + ", " + at + ")")
		}
	case *ir.Select:
		w.selectStmt(s)
	default:
		fail("unknown statement %T", s)
	}
}

func (w *writer) block(ss []ir.Stmt) {
	w.ind++
	w.stmts(ss)
	w.ind--
}

func (w *writer) ifStmt(s *ir.If, kw string) {
	w.line(kw + bare(w.expr(s.Cond)) + " {")
	w.block(s.Then)
	if len(s.Else) == 1 {
		if e, ok := s.Else[0].(*ir.If); ok {
			w.b.WriteString(strings.Repeat("\t", w.ind) + "} else ")
			save := w.ind
			w.ind = 0
			w.line("if " + bare(w.expr(e.Cond)) + " {")
			w.ind = save
			w.block(e.Then)
			w.elseTail(e.Else)
			return
		}
	}
	w.elseTail(s.Else)
}

func (w *writer) elseTail(els []ir.Stmt) {
	if len(els) == 0 {
		w.line("}")
		return
	}
	if len(els) == 1 {
		if e, ok := els[0].(*ir.If); ok {
			w.b.WriteString(strings.Repeat("\t", w.ind) + "} else ")
			save := w.ind
			w.ind = 0
			w.line("if " + bare(w.expr(e.Cond)) + " {")
			w.ind = save
			w.block(e.Then)
			w.elseTail(e.Else)
			return
		}
	}
	w.line("} else {")
	w.block(els)
	w.line("}")
}

func (w *writer) forStmt(s *ir.For) {
	name := func(i int) string {
		if i < len(s.Names) && w.used[s.Names[i]] {
			return local(s.Names[i])
		}
		return "_"
	}
	switch s.Kind {
	case ir.ForList:
		if n := name(0); n == "_" {
			w.line("for range " + bare(w.expr(s.Iter)) + " {")
		} else {
			w.line("for _, " + n + " := range " + bare(w.expr(s.Iter)) + " {")
		}
	case ir.ForMap:
		m := w.stable(s.Iter, "m")
		i := w.temp("i")
		w.line("for " + i + " := range " + m + ".Len() {")
		w.ind++
		if k := name(0); k != "_" {
			w.line(k + " := " + m + ".Key(" + i + ")")
		}
		if v := name(1); v != "_" {
			w.line(v + " := " + m + ".Val(" + i + ")")
		}
		w.ind--
	case ir.ForChan:
		ch := w.stable(s.Iter, "ch")
		w.line("for {")
		w.ind++
		n := name(0)
		ok := w.temp("ok")
		w.line(n + ", " + ok + " := " + w.mg.rt() + "Next(" + ch + ")")
		w.line("if !" + ok + " {")
		w.line("\tbreak")
		w.line("}")
		w.ind--
	}
	w.block(s.Body)
	w.line("}")
}

// stable gives an expression that may be evaluated more than once: a local as is, anything
// else stored in a new temporary first.
func (w *writer) stable(e ir.Expr, prefix string) string {
	if l, ok := e.(*ir.Local); ok {
		return w.local(l.Name)
	}
	t := w.temp(prefix)
	w.line(t + " := " + bare(w.expr(e)))
	return t
}

func (w *writer) local(n string) string {
	if a, ok := w.alias[n]; ok {
		return a
	}
	return local(n)
}

// ---- match ----

type binding struct {
	name string
	expr string
}

func (w *writer) match(s *ir.Match) {
	subj := make([]string, len(s.Subjects))
	usedSubj := make([]bool, len(s.Subjects))
	var pending []string // subject temporaries, declared before the chain
	for i, x := range s.Subjects {
		if l, ok := x.(*ir.Local); ok {
			subj[i] = w.local(l.Name)
			usedSubj[i] = true
			continue
		}
		t := w.temp("s")
		subj[i] = t
		pending = append(pending, t+" := "+bare(w.expr(x)))
	}
	type armCode struct {
		cond  string
		binds []binding
		arm   *ir.Arm
	}
	var arms []armCode
	for _, a := range s.Arms {
		var conds []string
		var binds []binding
		for i, p := range a.Patterns {
			c, bs := w.pattern(p, subj[i], s.Subjects[i].TypeOf())
			if len(c) > 0 || len(bs) > 0 {
				usedSubj[i] = true
			}
			conds = append(conds, c...)
			binds = append(binds, bs...)
		}
		if a.Guard != nil {
			conds = append(conds, w.guard(a, binds))
		}
		arms = append(arms, armCode{cond: strings.Join(conds, " && "), binds: binds, arm: a})
	}
	for i, p := range pending {
		w.line(p)
		if !usedSubj[i] {
			name, _, _ := strings.Cut(p, " :=")
			w.line("_ = " + name)
		}
	}
	emitBody := func(a armCode) {
		for _, b := range a.binds {
			if usesLocal(a.arm.Body, b.name) {
				w.line(local(b.name) + " := " + b.expr)
			}
		}
		w.stmts(a.arm.Body)
	}
	if len(arms) == 1 && arms[0].arm.Guard == nil {
		w.line("{")
		w.ind++
		emitBody(arms[0])
		w.ind--
		w.line("}")
		return
	}
	for i, a := range arms {
		last := i == len(arms)-1
		switch {
		case i == 0 && a.cond == "":
			w.line("if true {")
		case i == 0:
			w.line("if " + a.cond + " {")
		case last && a.arm.Guard == nil:
			w.line("} else {")
		case a.cond == "":
			w.line("} else if true {")
		default:
			w.line("} else if " + a.cond + " {")
		}
		w.ind++
		emitBody(a)
		w.ind--
	}
	w.line("}")
}

// guard gives an arm's guard as a condition: the pattern bindings are inlined (they are pure
// accesses of stored subjects); a guard that needs statements runs in a function literal.
func (w *writer) guard(a *ir.Arm, binds []binding) string {
	if len(a.GuardPre) == 0 {
		save := w.alias
		w.alias = map[string]string{}
		for k, v := range save {
			w.alias[k] = v
		}
		for _, b := range binds {
			w.alias[b.name] = b.expr
		}
		g := paren(w.expr(a.Guard))
		w.alias = save
		return g
	}
	sub := &writer{mg: w.mg, used: w.used, temps: w.temps, alias: w.alias, ind: 1, ret: append(w.ret, &ir.Type{Kind: ir.TBool})}
	for _, b := range binds {
		if usesLocal(a.GuardPre, b.name) || usesLocal([]ir.Stmt{&ir.Eval{X: a.Guard}}, b.name) {
			sub.line(local(b.name) + " := " + b.expr)
		}
	}
	for _, s := range a.GuardPre {
		if r, ok := s.(*ir.Return); ok {
			_ = r
			fail("a guard that can return from its function is not supported by the Go target")
		}
	}
	sub.stmts(a.GuardPre)
	sub.line("return " + bare(sub.expr(a.Guard)))
	return "func() bool {\n" + sub.b.String() + "}()"
}

// pattern gives the conditions a pattern tests on the value v (a Go expression of type t) and
// the bindings it makes.
func (w *writer) pattern(p ir.Pattern, v string, t *ir.Type) ([]string, []binding) {
	switch p := p.(type) {
	case *ir.PWild:
		return nil, nil
	case *ir.PBind:
		return nil, []binding{{name: p.Name, expr: v}}
	case *ir.PLit:
		lit := w.ctx(p.Lit)
		switch p.Lit.T.Kind {
		case ir.TInt, ir.TFloat, ir.TStr, ir.TBool:
			return []string{v + " == " + lit}, nil
		}
		return []string{w.mg.rt() + "Eq(" + v + ", " + w.expr(p.Lit) + ")"}, nil
	case *ir.PCase:
		et := p.Type
		if et == nil {
			et = t
		}
		var conds []string
		var binds []binding
		var payload []string
		var ftypes []*ir.Type
		if et.Module == "" {
			switch et.Name + "." + p.Case {
			case "Opt.Some":
				conds = append(conds, v+".Ok")
				payload, ftypes = []string{v + ".Value"}, []*ir.Type{et.Args[0]}
			case "Opt.None":
				conds = append(conds, "!"+v+".Ok")
			case "Result.Ok":
				conds = append(conds, v+".Ok")
				payload, ftypes = []string{v + ".Value"}, []*ir.Type{et.Args[0]}
			case "Result.Err":
				conds = append(conds, "!"+v+".Ok")
				payload, ftypes = []string{v + ".Error"}, []*ir.Type{et.Args[1]}
			default:
				fail("unknown prelude case %s.%s", et.Name, p.Case)
			}
		} else {
			ct := w.mg.namedType(et, p.Case)
			conds = append(conds, w.mg.rt()+"Is["+ct+"]("+v+")")
			def := w.mg.typeDefOf(et)
			c := caseDef(def, p.Case)
			sub := typeSubst(def.Params, et.Args)
			for _, f := range c.Fields {
				payload = append(payload, v+".("+ct+")."+w.mg.fieldName(et, p.Case, f.Name))
				ftypes = append(ftypes, substType(f.Type, sub))
			}
		}
		for i, a := range p.Args {
			if i >= len(payload) {
				break
			}
			c, bs := w.pattern(a, payload[i], ftypes[i])
			conds = append(conds, c...)
			binds = append(binds, bs...)
		}
		return conds, binds
	}
	fail("unknown pattern %T", p)
	return nil, nil
}

func caseDef(d *ir.TypeDef, name string) *ir.CaseDef {
	if d == nil {
		fail("unknown enum for case %s", name)
	}
	for _, c := range d.Cases {
		if c.Name == name {
			return c
		}
	}
	fail("unknown case %s of %s", name, d.Name)
	return nil
}

func typeSubst(params []string, args []*ir.Type) map[string]*ir.Type {
	m := map[string]*ir.Type{}
	for i, p := range params {
		if i < len(args) {
			m[p] = args[i]
		}
	}
	return m
}

func substType(t *ir.Type, m map[string]*ir.Type) *ir.Type {
	if t == nil || len(m) == 0 {
		return t
	}
	if t.Kind == ir.TParam {
		if r, ok := m[t.Name]; ok {
			return r
		}
		return t
	}
	c := *t
	c.Args = nil
	for _, a := range t.Args {
		c.Args = append(c.Args, substType(a, m))
	}
	c.Ret = substType(t.Ret, m)
	return &c
}

// ---- select ----

func (w *writer) selectStmt(s *ir.Select) {
	var chans []string
	hasElse := false
	for _, a := range s.Arms {
		if a.Else {
			hasElse = true
			continue
		}
		chans = append(chans, bare(w.expr(a.Chan)))
	}
	arm, got := w.temp("arm"), w.temp("got")
	needGot := false
	for _, a := range s.Arms {
		if !a.Else && w.used[a.Name] && usesLocal(a.Body, a.Name) {
			needGot = true
		}
	}
	g := got
	if !needGot {
		g = "_"
	}
	w.line(arm + ", " + g + " := " + w.mg.rt() + "Select(" + strconv.FormatBool(hasElse) + ", " + strings.Join(chans, ", ") + ")")
	idx := 0
	for i, a := range s.Arms {
		cond := arm + " == -1"
		if !a.Else {
			cond = arm + " == " + strconv.Itoa(idx)
			idx++
		}
		switch {
		case i == 0 && len(s.Arms) == 1:
			w.line("{")
		case i == 0:
			w.line("if " + cond + " {")
		case i == len(s.Arms)-1:
			w.line("} else {")
		default:
			w.line("} else if " + cond + " {")
		}
		w.ind++
		if !a.Else && w.used[a.Name] && usesLocal(a.Body, a.Name) {
			w.line(local(a.Name) + " := " + got + ".(" + w.mg.goType(a.Type) + ")")
		}
		w.stmts(a.Body)
		w.ind--
	}
	w.line("}")
}

// ---- walking the IR ----

func usesLocal(ss []ir.Stmt, name string) bool {
	found := false
	walkStmts(ss, func(e ir.Expr) {
		if l, ok := e.(*ir.Local); ok && l.Name == name {
			found = true
		}
		if l, ok := e.(*ir.Lambda); ok {
			for _, c := range l.Captures {
				if c.Name == name {
					found = true
				}
			}
		}
	})
	return found
}

func walkStmts(ss []ir.Stmt, f func(ir.Expr)) {
	for _, s := range ss {
		walkStmt(s, f)
	}
}

func walkStmt(s ir.Stmt, f func(ir.Expr)) {
	switch s := s.(type) {
	case *ir.Let:
		walkExpr(s.Value, f)
	case *ir.Assign:
		walkExpr(s.Value, f)
	case *ir.Eval:
		walkExpr(s.X, f)
	case *ir.If:
		walkExpr(s.Cond, f)
		walkStmts(s.Then, f)
		walkStmts(s.Else, f)
	case *ir.Match:
		for _, x := range s.Subjects {
			walkExpr(x, f)
		}
		for _, a := range s.Arms {
			for _, p := range a.Patterns {
				walkPat(p, f)
			}
			walkStmts(a.GuardPre, f)
			walkExpr(a.Guard, f)
			walkStmts(a.Body, f)
		}
	case *ir.For:
		walkExpr(s.Iter, f)
		walkStmts(s.Body, f)
	case *ir.While:
		walkStmts(s.Pre, f)
		walkExpr(s.Cond, f)
		walkStmts(s.Body, f)
	case *ir.Return:
		walkExpr(s.Value, f)
	case *ir.Expect:
		walkExpr(s.Cond, f)
		walkExpr(s.Got, f)
		walkExpr(s.Want, f)
	case *ir.Select:
		for _, a := range s.Arms {
			walkExpr(a.Chan, f)
			walkStmts(a.Body, f)
		}
	}
}

func walkPat(p ir.Pattern, f func(ir.Expr)) {
	switch p := p.(type) {
	case *ir.PLit:
		walkExpr(p.Lit, f)
	case *ir.PCase:
		for _, a := range p.Args {
			walkPat(a, f)
		}
	}
}

func walkExpr(e ir.Expr, f func(ir.Expr)) {
	if e == nil {
		return
	}
	switch x := e.(type) {
	case nil:
		return
	case *ir.Lit:
		if x == nil {
			return
		}
	case *ir.Unary:
		walkExpr(x.X, f)
	case *ir.Binary:
		walkExpr(x.X, f)
		walkExpr(x.Y, f)
	case *ir.Cond:
		walkExpr(x.C, f)
		walkExpr(x.Th, f)
		walkExpr(x.El, f)
	case *ir.Call:
		for _, a := range x.Args {
			walkExpr(a, f)
		}
	case *ir.CallValue:
		walkExpr(x.Fn, f)
		for _, a := range x.Args {
			walkExpr(a, f)
		}
	case *ir.Prim:
		for _, a := range x.Args {
			walkExpr(a, f)
		}
	case *ir.GetField:
		walkExpr(x.X, f)
	case *ir.CaseName:
		walkExpr(x.X, f)
	case *ir.IsCase:
		walkExpr(x.X, f)
	case *ir.ListLit:
		for _, a := range x.Elems {
			walkExpr(a, f)
		}
	case *ir.MapLit:
		for i := range x.Keys {
			walkExpr(x.Keys[i], f)
			walkExpr(x.Vals[i], f)
		}
	case *ir.RecordLit:
		for _, a := range x.Fields {
			walkExpr(a, f)
		}
	case *ir.CaseLit:
		for _, a := range x.Args {
			walkExpr(a, f)
		}
	case *ir.Lambda:
		walkStmts(x.Body, f)
	case *ir.Format:
		for _, a := range x.Parts {
			walkExpr(a, f)
		}
	case *ir.Check:
		walkExpr(x.X, f)
	case *ir.Spawn:
		walkExpr(x.Fn, f)
		for _, a := range x.Args {
			walkExpr(a, f)
		}
	}
	f(e)
}
