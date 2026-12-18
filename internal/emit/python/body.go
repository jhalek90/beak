package python

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/jhalek90/beak/internal/emit"
	"github.com/jhalek90/beak/internal/ir"
)

// writer collects indented lines. pre holds lines (hoisted local defs) that must come before
// the statement being written.
type writer struct {
	mg  *modGen
	b   *strings.Builder
	ind int
	pre []string
}

func (w *writer) line(s string) {
	for _, p := range w.pre {
		w.b.WriteString(strings.Repeat("    ", w.ind))
		w.b.WriteString(p)
		w.b.WriteByte('\n')
	}
	w.pre = nil
	w.b.WriteString(strings.Repeat("    ", w.ind))
	w.b.WriteString(s)
	w.b.WriteByte('\n')
}

func (w *writer) block(ss []ir.Stmt) {
	w.ind++
	n := w.b.Len()
	for _, s := range ss {
		w.stmt(s)
	}
	if w.b.Len() == n {
		w.line("pass")
	}
	w.ind--
}

// ---- functions ----

func (mg *modGen) fn(b *strings.Builder, f *ir.Func) {
	for _, p := range f.TParams {
		mg.tvars[p] = true
	}
	b.WriteString("\n\n" + srcComment(f.Src, mg.m.File))
	var ps []string
	for _, p := range f.Params {
		ps = append(ps, pyName(p.Name)+": "+mg.hint(p.Type))
	}
	w := &writer{mg: mg, b: b}
	w.line("def " + pyName(f.Name) + "(" + strings.Join(ps, ", ") + ") -> " + mg.hint(f.Ret) + ":")
	w.ind++
	if f.Intent != "" {
		w.line(`"""` + docText(f.Intent) + `"""`)
	}
	contracts := !mg.cfg.NoContracts
	req, ens := f.Req, f.Ens
	if !contracts {
		req, ens = nil, nil
	}
	for _, c := range req {
		w.contract(c, f.Name)
	}
	// A function with the task effect waits for the tasks its call spawned before it returns
	// (D10): its body runs inside rt.enter()/rt.leave().
	task := hasTask(f.Effects)
	if len(ens) == 0 && !task {
		n := b.Len()
		for _, s := range f.Body {
			w.stmt(s)
		}
		if b.Len() == n && f.Intent == "" && len(req) == 0 {
			w.line("pass")
		}
		return
	}
	w.line("def body() -> " + mg.hint(f.Ret) + ":")
	w.block(f.Body)
	call := func(v string) {
		if task {
			w.line("_frame = rt.enter()")
		}
		w.line(v + " = body()")
		if task {
			w.line("rt.leave(_frame)")
		}
	}
	if len(ens) == 0 {
		call("result")
		w.line("return result")
		return
	}
	if f.EnsUnwrap {
		call("out")
		mg.imports["Some"] = true
		mg.imports["Ok"] = true
		w.line("if isinstance(out, (Some, Ok)):")
		w.ind++
		w.line("result = out.value")
		for _, c := range ens {
			w.contract(c, f.Name)
		}
		w.ind--
		w.line("return out")
		return
	}
	call("result")
	for _, c := range ens {
		w.contract(c, f.Name)
	}
	w.line("return result")
}

// hasTask reports whether a function declares the task effect (it may spawn).
func hasTask(effects []string) bool {
	for _, e := range effects {
		if e == "task" || strings.HasPrefix(e, "task.") {
			return true
		}
	}
	return false
}

func (w *writer) contract(c *ir.Contract, fn string) {
	for _, s := range c.Pre {
		w.stmt(s)
	}
	kind := "req"
	if c.Code == "E614" {
		kind = "ens"
	}
	cond := w.expr(&ir.Unary{Op: "not", X: c.Cond, T: &ir.Type{Kind: ir.TBool}}, 0)
	w.line("if " + cond + ":")
	w.ind++
	w.line("rt.trap(" + pyStr(c.Code) + ", " + pyStr(kind+" failed in "+fn+": "+c.Text) + ", " + pyStr(w.mg.at(c.Src)) + ")")
	w.ind--
}

// ---- examples ----

var nonWord = regexp.MustCompile(`[^a-z0-9]+`)

func (mg *modGen) examples(b *strings.Builder) {
	var exEntries, specEntries []string
	used := map[string]bool{}
	fnName := func(prefix, name string) string {
		base := prefix + strings.Trim(nonWord.ReplaceAllString(strings.ToLower(name), "_"), "_")
		n := base
		for i := 2; used[n]; i++ {
			n = base + "_" + strconv.Itoa(i)
		}
		used[n] = true
		return n
	}
	for _, t := range mg.m.Tests {
		b.WriteString("\n\n" + srcComment(t.Src, mg.m.File))
		w := &writer{mg: mg, b: b}
		if !t.Spec {
			name := fnName("example_", t.Name)
			w.line("def " + name + "(t: rt.Tester) -> None:")
			w.ind++
			w.line(`"""Example ` + pyStr(t.Name) + `."""`)
			for _, s := range t.Body {
				w.stmt(s)
			}
			exEntries = append(exEntries, "    ("+pyStr(t.Name)+", "+name+"),")
			mg.tests = append(mg.tests, testEntry{name: t.Name, fn: name})
			continue
		}
		name := fnName("spec_", t.Name)
		ps := []string{"t: rt.Tester"}
		var names, descs []string
		for _, p := range t.Forall {
			ps = append(ps, pyName(p.Name)+": "+mg.hint(p.Type))
			names = append(names, pyStr(p.Name))
			descs = append(descs, mg.desc(p.Type))
		}
		w.line("def " + name + "(" + strings.Join(ps, ", ") + ") -> None:")
		w.ind++
		w.line(`"""Spec ` + pyStr(t.Name) + `: one case; the cases are in ` + strings.ToUpper(name) + `_CASES."""`)
		for _, s := range t.Body {
			w.stmt(s)
		}
		w.ind--
		in := mg.cfg.Specs[emit.SpecKey(mg.m.Name, t.Name)]
		cases := strings.ToUpper(name) + "_CASES"
		seed := "None"
		b.WriteString("\n\n# The inputs of spec " + pyStr(t.Name) + ", drawn by beak's generators")
		if in != nil {
			seed = strconv.FormatUint(in.Seed, 10)
			b.WriteString(" (seed " + seed + ", " + strconv.Itoa(len(in.Cases)) + " cases)")
		}
		b.WriteString(": JSON per parameter.\n")
		if in != nil && in.Fail != "" {
			b.WriteString("# Generation stopped: " + in.Fail + "\n")
		}
		b.WriteString(cases + " = (\n")
		if in != nil {
			for _, c := range in.Cases {
				var vs []string
				for _, v := range c {
					vs = append(vs, pyStr(v))
				}
				tail := ")"
				if len(vs) == 1 {
					tail = ",)"
				}
				b.WriteString("    (" + strings.Join(vs, ", ") + tail + ",\n")
			}
		}
		b.WriteString(")\n")
		tup := func(xs []string) string {
			if len(xs) == 1 {
				return "(" + xs[0] + ",)"
			}
			return "(" + strings.Join(xs, ", ") + ")"
		}
		specEntries = append(specEntries, "    ("+pyStr(t.Name)+", "+name+", "+tup(names)+", "+tup(descs)+", "+cases+", "+seed+"),")
		mg.tests = append(mg.tests, testEntry{spec: true, name: t.Name, fn: name, index: len(specEntries) - 1})
	}
	b.WriteString("\n\nEXAMPLES = [\n")
	for _, e := range exEntries {
		b.WriteString(e + "\n")
	}
	b.WriteString("]\n")
	b.WriteString("\nSPECS = [\n")
	for _, e := range specEntries {
		b.WriteString(e + "\n")
	}
	b.WriteString("]\n")
	b.WriteString("\n# Entry points: python -m PACKAGE MODULE FUNCTION [JSON...] calls a function with the real\n")
	b.WriteString("# effects (rt.run_main); each argument is JSON decoded into the parameter's type.\n")
	b.WriteString("ENTRY = {\n")
	for _, f := range mg.m.Funcs {
		var ds []string
		for _, p := range f.Params {
			ds = append(ds, mg.desc(p.Type))
		}
		tup := "()"
		switch len(ds) {
		case 0:
		case 1:
			tup = "(" + ds[0] + ",)"
		default:
			tup = "(" + strings.Join(ds, ", ") + ")"
		}
		b.WriteString("    " + pyStr(f.Name) + ": (" + pyName(f.Name) + ", " + tup + "),\n")
	}
	b.WriteString("}\n")
	if len(mg.tests) > 0 {
		b.WriteString("\n\nif __name__ == \"__main__\":\n    rt.main_examples(BEAK_FILE, EXAMPLES, SPECS)\n")
	}
}

// testEntry is one example or spec, for the generated unittest file.
type testEntry struct {
	spec  bool
	name  string // the Beak name
	fn    string // the generated function
	index int    // specs: the index in SPECS
}

// ---- statements ----

func (w *writer) stmt(s ir.Stmt) {
	w.markStmt(s)
	switch s := s.(type) {
	case *ir.Let:
		if s.Value == nil {
			return
		}
		v := w.expr(s.Value, 0)
		w.line(pyName(s.Name) + " = " + v)
		if s.Fake != "" {
			w.line("rt.install_fake(" + pyStr(s.Fake) + ", " + pyName(s.Name) + ")")
		}
	case *ir.Assign:
		w.line(pyName(s.Name) + " = " + w.expr(s.Value, 0))
	case *ir.Eval:
		w.line(w.expr(s.X, 0))
	case *ir.If:
		w.ifStmt(s, "if ")
	case *ir.Match:
		w.match(s)
	case *ir.For:
		it := w.iter(s.Iter)
		var names []string
		for _, n := range s.Names {
			names = append(names, pyName(n))
		}
		switch s.Kind {
		case ir.ForMap:
			if len(names) == 2 {
				it += ".items()"
			}
		case ir.ForChan:
			it = "rt.chan_iter(" + it + ")"
		}
		w.line("for " + strings.Join(names, ", ") + " in " + it + ":")
		w.block(s.Body)
	case *ir.While:
		if len(s.Pre) == 0 {
			w.line("while " + w.expr(s.Cond, 0) + ":")
			w.block(s.Body)
			return
		}
		w.line("while True:")
		w.ind++
		for _, p := range s.Pre {
			w.stmt(p)
		}
		w.line("if " + w.expr(&ir.Unary{Op: "not", X: s.Cond, T: &ir.Type{Kind: ir.TBool}}, 0) + ":")
		w.ind++
		w.line("break")
		w.ind--
		w.ind--
		w.block(s.Body)
	case *ir.Return:
		if s.Value == nil {
			w.line("return")
		} else {
			w.line("return " + w.expr(s.Value, 0))
		}
	case *ir.Break:
		w.line("break")
	case *ir.Continue:
		w.line("continue")
	case *ir.Expect:
		if s.Cond != nil {
			w.line("t.expect(" + w.expr(s.Cond, 0) + ", " + pyStr(s.Text) + ")")
		} else {
			got := w.expr(s.Got, 0)
			want := w.expr(s.Want, 0)
			w.line("t.expect_eq(" + got + ", " + want + ", " + pyStr(s.Text) + ")")
		}
	case *ir.Select:
		var chans []string
		hasElse := "False"
		for _, a := range s.Arms {
			if a.Else {
				hasElse = "True"
			} else {
				chans = append(chans, w.expr(a.Chan, 0))
			}
		}
		w.line("arm, received = rt.select((" + strings.Join(chans, ", ") + ",), " + hasElse + ")")
		k := 0
		for i, a := range s.Arms {
			kw := "elif"
			if i == 0 {
				kw = "if"
			}
			if a.Else {
				w.line("else:")
			} else {
				w.line(kw + " arm == " + strconv.Itoa(k) + ":")
				k++
			}
			w.ind++
			if !a.Else && a.Name != "_" {
				w.line(pyName(a.Name) + " = received")
			}
			w.ind--
			w.block(a.Body)
		}
	default:
		panic(fmt.Sprintf("statement %T", s))
	}
}

func (w *writer) ifStmt(s *ir.If, kw string) {
	w.line(kw + w.expr(s.Cond, 0) + ":")
	w.block(s.Then)
	if len(s.Else) == 0 {
		return
	}
	if len(s.Else) == 1 {
		if e, ok := s.Else[0].(*ir.If); ok && !w.needsPre(e.Cond) {
			w.ifStmt(e, "elif ")
			return
		}
	}
	w.line("else:")
	w.block(s.Else)
}

// needsPre reports whether emitting e would hoist definitions (so it cannot sit in an elif).
func (w *writer) needsPre(e ir.Expr) bool {
	probe := &writer{mg: w.mg, b: &strings.Builder{}, ind: w.ind}
	saved := w.mg.lamN
	probe.expr(e, 0)
	w.mg.lamN = saved
	return len(probe.pre) > 0
}

func (w *writer) match(s *ir.Match) {
	var subj []string
	for _, x := range s.Subjects {
		subj = append(subj, w.expr(x, 0))
	}
	if len(subj) == 1 {
		w.line("match " + subj[0] + ":")
	} else {
		w.line("match " + strings.Join(subj, ", ") + ":")
	}
	w.ind++
	for _, a := range s.Arms {
		var ps []string
		for _, p := range a.Patterns {
			ps = append(ps, w.pattern(p))
		}
		head := "case " + strings.Join(ps, ", ")
		if a.Guard != nil {
			if len(a.GuardPre) > 0 {
				panic("a match guard that needs statements is not supported by the Python emitter yet")
			}
			head += " if " + w.expr(a.Guard, 0)
		}
		w.line(head + ":")
		w.block(a.Body)
	}
	w.ind--
}

func (w *writer) pattern(p ir.Pattern) string {
	switch p := p.(type) {
	case *ir.PWild:
		return "_"
	case *ir.PBind:
		return pyName(p.Name)
	case *ir.PLit:
		switch p.Lit.T.Kind {
		case ir.TInt, ir.TBig, ir.TStr, ir.TBool:
			s, _ := w.expr(p.Lit, 0), 0
			return s
		case ir.TFloat:
			if v := p.Lit.Value; v != "NaN" && v != "Inf" && v != "-Inf" {
				return v
			}
		}
		panic("a " + ir.TypeText(p.Lit.T) + " literal pattern is not supported by the Python emitter yet")
	case *ir.PCase:
		var as []string
		for _, a := range p.Args {
			as = append(as, w.pattern(a))
		}
		return w.mg.caseRef(p.Type, p.Case) + "(" + strings.Join(as, ", ") + ")"
	}
	panic("pattern")
}

// ---- expressions ----

// Precedence levels of Python expressions (higher binds tighter).
const (
	pLambda = iota
	pCond
	pOr
	pAnd
	pNot
	pCmp
	pAdd
	pMul
	pUnary
	pAtom
)

func paren(s string, have, need int) string {
	if have < need {
		return "(" + s + ")"
	}
	return s
}

// expr emits e for a context that needs at least precedence need.
func (w *writer) expr(e ir.Expr, need int) string {
	s, p := w.expr1(e)
	return paren(s, p, need)
}

func (w *writer) args(xs []ir.Expr) string {
	var as []string
	for _, x := range xs {
		as = append(as, w.expr(x, pLambda))
	}
	return strings.Join(as, ", ")
}

func (w *writer) rtCall(name string, xs ...ir.Expr) (string, int) {
	return "rt." + name + "(" + w.args(xs) + ")", pAtom
}

func (w *writer) expr1(e ir.Expr) (string, int) {
	mg := w.mg
	switch e := e.(type) {
	case *ir.Lit:
		return w.lit(e)
	case *ir.Local:
		return pyName(e.Name), pAtom
	case *ir.FuncRef:
		if e.Module != "" && e.Module != mg.m.Name {
			return pyName(e.Module) + "." + pyName(e.Name), pAtom
		}
		return pyName(e.Name), pAtom
	case *ir.PreludeRef:
		return w.preludeRef(e)
	case *ir.Unary:
		if e.Op == "not" {
			if b, ok := e.X.(*ir.Unary); ok && b.Op == "not" {
				return w.expr1(b.X)
			}
			if b, ok := e.X.(*ir.Binary); ok && b.Op == "in" {
				if s, p := w.binary(b); p == pCmp {
					return strings.Replace(s, " in ", " not in ", 1), pCmp
				}
			}
			return "not " + w.expr(e.X, pNot), pNot
		}
		switch e.T.Kind {
		case ir.TInt:
			return w.rtCall("int_neg", e.X)
		case ir.TDec:
			return w.rtCall("dec_neg", e.X)
		}
		return "-" + w.expr(e.X, pUnary), pUnary
	case *ir.Binary:
		return w.binary(e)
	case *ir.Cond:
		return w.expr(e.Th, pOr) + " if " + w.expr(e.C, pOr) + " else " + w.expr(e.El, pCond), pCond
	case *ir.Call:
		name := pyName(e.Name)
		if e.Module != "" && e.Module != mg.m.Name {
			name = pyName(e.Module) + "." + name
		}
		return name + "(" + w.args(e.Args) + ")", pAtom
	case *ir.CallValue:
		return w.expr(e.Fn, pAtom) + "(" + w.args(e.Args) + ")", pAtom
	case *ir.Prim:
		return w.prim(e)
	case *ir.GetField:
		return w.expr(e.X, pAtom) + "." + pyName(e.Name), pAtom
	case *ir.CaseName:
		return w.rtCall("case_name", e.X)
	case *ir.IsCase:
		return "isinstance(" + w.expr(e.X, pLambda) + ", " + mg.caseRef(e.Enum, e.Case) + ")", pAtom
	case *ir.ListLit:
		switch len(e.Elems) {
		case 0:
			return "()", pAtom
		case 1:
			return "(" + w.expr(e.Elems[0], pLambda) + ",)", pAtom
		}
		return "(" + w.args(e.Elems) + ")", pAtom
	case *ir.MapLit:
		mg.imports["Map"] = true
		if len(e.Keys) == 0 {
			return "Map()", pAtom
		}
		var es []string
		for i := range e.Keys {
			es = append(es, w.expr(e.Keys[i], pLambda)+": "+w.expr(e.Vals[i], pLambda))
		}
		return "Map({" + strings.Join(es, ", ") + "})", pAtom
	case *ir.RecordLit:
		var fs []string
		for i, n := range e.Names {
			fs = append(fs, pyName(n)+"="+w.expr(e.Fields[i], pLambda))
		}
		return mg.typeRef(e.T) + "(" + strings.Join(fs, ", ") + ")", pAtom
	case *ir.CaseLit:
		if e.T.Module == "" && e.Case == "None" {
			mg.imports["NONE"] = true
			return "NONE", pAtom
		}
		return mg.caseRef(e.T, e.Case) + "(" + w.args(e.Args) + ")", pAtom
	case *ir.Lambda:
		return w.lambda(e)
	case *ir.Format:
		return w.format(e)
	case *ir.Check:
		if mg.cfg.NoContracts {
			return w.expr1(e.X)
		}
		return "rt.check(" + w.expr(e.X, pLambda) + ", " + mg.desc(e.Want) + ", " + pyStr(mg.at(e.Src)) + ")", pAtom
	case *ir.Spawn:
		return "rt.spawn(" + w.args(append([]ir.Expr{e.Fn}, e.Args...)) + ")", pAtom
	}
	panic(fmt.Sprintf("expression %T", e))
}

func (w *writer) lit(e *ir.Lit) (string, int) {
	switch e.T.Kind {
	case ir.TInt, ir.TBig:
		if strings.HasPrefix(e.Value, "-") {
			return e.Value, pUnary
		}
		return e.Value, pAtom
	case ir.TFloat:
		switch e.Value {
		case "NaN":
			return `float("nan")`, pAtom
		case "Inf":
			return `float("inf")`, pAtom
		case "-Inf":
			return `float("-inf")`, pAtom
		}
		if strings.HasPrefix(e.Value, "-") {
			return e.Value, pUnary
		}
		return e.Value, pAtom
	case ir.TDec:
		return "rt.dec(" + pyStr(e.Value) + ")", pAtom
	case ir.TStr:
		return pyStr(e.Value), pAtom
	case ir.TBool:
		if e.Value == "true" {
			return "True", pAtom
		}
		return "False", pAtom
	}
	return "None", pAtom
}

func (w *writer) binary(e *ir.Binary) (string, int) {
	k := e.Operand.Kind
	infix := func(op string, p int) (string, int) {
		return w.expr(e.X, p) + " " + op + " " + w.expr(e.Y, p+1), p
	}
	switch e.Op {
	case "and":
		return w.expr(e.X, pAnd) + " and " + w.expr(e.Y, pAnd+1), pAnd
	case "or":
		return w.expr(e.X, pOr) + " or " + w.expr(e.Y, pOr+1), pOr
	case "eq", "ne":
		if w.mg.g.hasFloat(e.Operand, map[string]bool{}) {
			s := "rt.eq(" + w.args([]ir.Expr{e.X, e.Y}) + ")"
			if e.Op == "ne" {
				return "not " + s, pNot
			}
			return s, pAtom
		}
		if e.Op == "eq" {
			return w.expr(e.X, pCmp+1) + " == " + w.expr(e.Y, pCmp+1), pCmp
		}
		return w.expr(e.X, pCmp+1) + " != " + w.expr(e.Y, pCmp+1), pCmp
	case "lt", "le", "gt", "ge":
		op := map[string]string{"lt": "<", "le": "<=", "gt": ">", "ge": ">="}[e.Op]
		return w.expr(e.X, pCmp+1) + " " + op + " " + w.expr(e.Y, pCmp+1), pCmp
	case "in":
		if k == ir.TList && len(e.Operand.Args) > 0 && w.mg.g.hasFloat(e.Operand.Args[0], map[string]bool{}) {
			return w.rtCall("contains", e.Y, e.X)
		}
		if k == ir.TList || k == ir.TMap || k == ir.TStr {
			return w.expr(e.X, pCmp+1) + " in " + w.expr(e.Y, pCmp+1), pCmp
		}
		return w.rtCall("contains", e.Y, e.X)
	}
	switch k {
	case ir.TInt:
		return w.rtCall("int_"+e.Op, e.X, e.Y)
	case ir.TDec:
		return w.rtCall("dec_"+e.Op, e.X, e.Y)
	case ir.TBig:
		switch e.Op {
		case "div", "rem":
			return w.rtCall("big_"+e.Op, e.X, e.Y)
		}
	case ir.TFloat:
		switch e.Op {
		case "div", "rem":
			return w.rtCall("float_"+e.Op, e.X, e.Y)
		}
	}
	switch e.Op {
	case "add":
		return infix("+", pAdd)
	case "sub":
		return infix("-", pAdd)
	case "mul":
		return infix("*", pMul)
	}
	panic("operator " + e.Op + " on " + ir.TypeText(e.Operand))
}

func (w *writer) format(e *ir.Format) (string, int) {
	simple := true
	var parts []string
	for _, p := range e.Parts {
		if l, ok := p.(*ir.Lit); ok && l.T.Kind == ir.TStr {
			parts = append(parts, l.Value)
			continue
		}
		var s string
		switch p.TypeOf().Kind {
		case ir.TStr, ir.TInt, ir.TBig:
			s = w.expr(p, pLambda)
		default:
			s = "rt.text(" + w.expr(p, pLambda) + ")"
		}
		if strings.ContainsAny(s, "\"'\\{}#\n") {
			simple = false
		}
		parts = append(parts, "{"+s+"}")
	}
	if simple {
		var b strings.Builder
		for i, p := range e.Parts {
			if l, ok := p.(*ir.Lit); ok && l.T.Kind == ir.TStr {
				q := pyStr(l.Value)
				q = q[1 : len(q)-1]
				q = strings.ReplaceAll(strings.ReplaceAll(q, "{", "{{"), "}", "}}")
				b.WriteString(q)
			} else {
				b.WriteString(parts[i])
			}
		}
		return `f"` + b.String() + `"`, pAtom
	}
	var xs []string
	for _, p := range e.Parts {
		switch p.TypeOf().Kind {
		case ir.TStr:
			xs = append(xs, w.expr(p, pAdd+1))
		case ir.TInt, ir.TBig:
			xs = append(xs, "str("+w.expr(p, pLambda)+")")
		default:
			xs = append(xs, "rt.text("+w.expr(p, pLambda)+")")
		}
	}
	return strings.Join(xs, " + "), pAdd
}

// lambda emits a Python lambda when the body is one return, else hoists a local def.
func (w *writer) lambda(e *ir.Lambda) (string, int) {
	var ps []string
	for _, p := range e.Params {
		ps = append(ps, pyName(p.Name))
	}
	for _, c := range e.Captures {
		if c.PerIter {
			ps = append(ps, pyName(c.Name)+"="+pyName(c.Name))
		}
	}
	if len(e.Body) == 1 {
		if r, ok := e.Body[0].(*ir.Return); ok && r.Value != nil {
			sub := &writer{mg: w.mg, b: &strings.Builder{}, ind: 0}
			body := sub.expr(r.Value, pLambda)
			if len(sub.pre) == 0 {
				head := "lambda"
				if len(ps) > 0 {
					head += " " + strings.Join(ps, ", ")
				}
				return head + ": " + body, pLambda
			}
		}
	}
	w.mg.lamN++
	name := "_f" + strconv.Itoa(w.mg.lamN)
	var b strings.Builder
	sub := &writer{mg: w.mg, b: &b, ind: 1}
	for _, s := range e.Body {
		sub.stmt(s)
	}
	lines := []string{"def " + name + "(" + strings.Join(ps, ", ") + "):"}
	for _, l := range strings.Split(strings.TrimRight(b.String(), "\n"), "\n") {
		lines = append(lines, l)
	}
	w.pre = append(w.pre, lines...)
	return name, pAtom
}

// preludeRef wraps a prelude operation used as a function value in a lambda.
func (w *writer) preludeRef(e *ir.PreludeRef) (string, int) {
	var args []ir.Expr
	var ps []string
	if e.T.Kind == ir.TFn {
		for i, a := range e.T.Args {
			n := "x" + strconv.Itoa(i+1)
			ps = append(ps, n)
			args = append(args, &ir.Local{T: a, Name: n})
		}
	}
	body, _ := w.prim(&ir.Prim{T: e.T.Ret, Op: e.Op, Args: args})
	return "lambda " + strings.Join(ps, ", ") + ": " + body, pLambda
}

// iter emits a value that is only iterated: a range needs no tuple around it.
func (w *writer) iter(e ir.Expr) string {
	if p, ok := e.(*ir.Prim); ok && p.Op == "range" {
		return "range(" + w.args(p.Args) + ")"
	}
	return w.expr(e, pOr)
}

// simpleLambda gives the parameter and body text of a one-parameter lambda whose body is a
// single expression, so map/filter/any/all can be written as generator expressions.
func (w *writer) simpleLambda(x ir.Expr) (string, string, bool) {
	l, ok := x.(*ir.Lambda)
	if !ok || len(l.Params) != 1 || len(l.Body) != 1 {
		return "", "", false
	}
	for _, c := range l.Captures {
		if c.PerIter {
			return "", "", false
		}
	}
	r, ok := l.Body[0].(*ir.Return)
	if !ok || r.Value == nil {
		return "", "", false
	}
	sub := &writer{mg: w.mg, b: &strings.Builder{}}
	body := sub.expr(r.Value, pOr)
	if len(sub.pre) > 0 {
		return "", "", false
	}
	return pyName(l.Params[0].Name), body, true
}

var simpleOps = map[string]string{
	"count": "count", "filter.map": "filter_map", "map.map": "map_map", "fold": "fold",
	"sum.int": "sum_int", "sum.big": "sum_big", "sum.float": "sum_float", "sum.dec": "sum_dec",
	"min.list": "min_list", "max.list": "max_list", "min.2": "min2", "max.2": "max2",
	"sort": "sort", "sort_by": "sort_by", "group_by": "group_by", "distinct": "distinct",
	"first": "first", "last": "last", "at.list": "at_list", "at.str": "str_at",
	"slice.list": "slice_list", "slice.str": "str_slice", "find.list": "find_list",
	"find.str": "str_find", "flat_map": "flat_map", "join": "join", "get": "get", "put": "put",
	"remove": "remove", "keys": "keys", "values": "values", "entries": "entries",
	"unwrap_or.opt": "unwrap_or", "unwrap_or.result": "unwrap_or", "ok_or": "ok_or",
	"split": "split", "trim": "trim", "lower": "lower", "upper": "upper", "replace": "replace",
	"matches": "matches", "abs.int": "int_abs", "abs.dec": "dec_abs", "pow.int": "int_pow",
	"pow.big": "big_pow", "pow.float": "float_pow", "pow.dec": "dec_pow", "div": "dec_div",
	"int.float": "to_int", "int.dec": "to_int", "int.big": "to_int", "float.int": "to_float",
	"float.big": "to_float", "float.dec": "to_float", "dec.int": "to_dec", "dec.big": "to_dec",
	"dec.float": "to_dec", "big.dec": "to_big", "big.float": "to_big",
	"parse_int": "parse_int", "parse_float": "parse_float", "parse_dec": "parse_dec",
	"json.encode": "json_encode", "http.reply": "http_reply", "http.get": "http_get",
	"db.has": "db_has", "db.get": "db_get", "db.insert": "db_insert", "db.delete": "db_delete",
	"clock.now": "clock_now", "random.int": "random_int", "env.get": "env_get",
	"fs.read": "fs_read", "fs.write": "fs_write", "log.info": "log_info",
	"chan": "chan", "send": "send", "recv": "recv", "close": "close", "wait": "wait",
	"memdb": "memdb", "fixed_clock": "fixed_clock", "seeded": "seeded", "mem_fs": "mem_fs",
	"any": "any_", "all": "all_", "map.list": "map_list", "filter.list": "filter_list",
	"range": "range_", "reverse": "reverse",
}

func (w *writer) prim(e *ir.Prim) (string, int) {
	a := e.Args
	switch e.Op {
	case "len.list", "len.str", "len.map":
		return "len(" + w.expr(a[0], pLambda) + ")", pAtom
	case "int.int", "float.float", "dec.dec", "big.big", "big.int":
		return w.expr1(a[0])
	case "abs.big", "abs.float":
		return "abs(" + w.expr(a[0], pLambda) + ")", pAtom
	case "str":
		switch a[0].TypeOf().Kind {
		case ir.TStr:
			return w.expr1(a[0])
		case ir.TInt, ir.TBig:
			return "str(" + w.expr(a[0], pLambda) + ")", pAtom
		}
		return w.rtCall("text", a[0])
	case "starts_with", "ends_with":
		m := map[string]string{"starts_with": "startswith", "ends_with": "endswith"}[e.Op]
		return w.expr(a[0], pAtom) + "." + m + "(" + w.expr(a[1], pLambda) + ")", pAtom
	case "reverse":
		return w.expr(a[0], pAtom) + "[::-1]", pAtom
	case "range":
		return "tuple(range(" + w.args(a) + "))", pAtom
	case "join":
		if l, ok := a[1].(*ir.Lit); ok {
			return w.expr(l, pAtom) + ".join(" + w.expr(a[0], pLambda) + ")", pAtom
		}
	case "map.list":
		if p, body, ok := w.simpleLambda(a[1]); ok {
			return "tuple(" + body + " for " + p + " in " + w.iter(a[0]) + ")", pAtom
		}
	case "filter.list":
		if p, body, ok := w.simpleLambda(a[1]); ok {
			return "tuple(" + p + " for " + p + " in " + w.iter(a[0]) + " if " + body + ")", pAtom
		}
	case "any", "all":
		if p, body, ok := w.simpleLambda(a[1]); ok {
			return e.Op + "(" + body + " for " + p + " in " + w.iter(a[0]) + ")", pAtom
		}
	case "json.decode":
		return "rt.json_decode(" + w.expr(a[0], pLambda) + ", " + w.mg.desc(e.TypeArg) + ")", pAtom
	}
	if n, ok := simpleOps[e.Op]; ok {
		return w.rtCall(n, a...)
	}
	panic("prelude operation " + e.Op + " is not supported by the Python emitter")
}
