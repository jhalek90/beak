package types

import (
	"fmt"
	"math/big"
	"sort"
	"strings"

	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/diag"
)

type local struct {
	name    string
	typ     *Type
	kind    string // let, var, param, for, given, arm, select, lambda
	mutable bool
	used    bool
	node    ast.Node
}

type scope struct {
	parent *scope
	names  map[string]*local
}

// fnCtx checks the body of one definition.
type fnCtx struct {
	p      *Program
	m      *module
	r      *reporter
	info   *Info
	sc     *scope
	ret    *Type // the function's return type; nil in examples and specs
	result *Type // the type of `result` inside ens
	inTest bool
	lambda int
	spawn  int
	loops  int
	owner  ast.Node
	locals []*local
	// effects (effects.go)
	uses       []effUse
	lamEffs    []map[string]bool // the effects of the lambdas being checked, innermost last
	inContract bool
	contracts  []*ast.Contract   // the Bool contracts, for E404
	noEffFlow  map[ast.Expr]bool // arguments of prelude higher-order functions
}

func (c *fnCtx) open() { c.sc = &scope{parent: c.sc, names: map[string]*local{}} }
func (c *fnCtx) shut() { c.sc = c.sc.parent }

func (c *fnCtx) lookup(name string) *local {
	for s := c.sc; s != nil; s = s.parent {
		if l, ok := s.names[name]; ok {
			return l
		}
	}
	return nil
}

// bind adds a local name. Redefining a name in the same block is E207; a nested block may
// shadow an outer name.
func (c *fnCtx) bind(name string, t *Type, kind string, mutable bool, node ast.Node) *local {
	if name == "_" || name == "" {
		return nil
	}
	if old, ok := c.sc.names[name]; ok && old.kind != "param" {
		c.r.report("E207", node, "", name, nil, "%s is already defined in this block; pick another name", name)
	}
	l := &local{name: name, typ: t, kind: kind, mutable: mutable, node: node}
	c.sc.names[name] = l
	c.locals = append(c.locals, l)
	if _, isFn := c.owner.(*ast.FnDecl); kind != "arm" && kind != "lambda" && kind != "select" && !(isFn && kind == "param") {
		c.info.binds[c.owner] = append(c.info.binds[c.owner], binding{kind: kind, name: name, typ: t, node: node})
	}
	return l
}

func (c *fnCtx) record(x ast.Expr, t *Type) *Type {
	if t == nil {
		t = tErr
	}
	c.info.Types[x] = t
	return t
}

// expect checks x against want: inference with want as a hint, then the flow check.
func (c *fnCtx) expect(x ast.Expr, want *Type) *Type {
	t := c.infer(x, want)
	c.flow(x, t, want)
	return t
}

// flow checks that a value of type got, computed by x, may go where want is expected: the base
// types must unify (E202), and a refinement of want is either proven (constant or implied by
// got's own refinement), violated by a constant (E204), or left to a runtime check (Checks).
func (c *fnCtx) flow(x ast.Expr, got, want *Type) {
	if want == nil || got == nil {
		return
	}
	c.p.u.consFail = nil
	if !c.p.u.unify(got, want) {
		if bad := c.p.u.consFail; bad != nil {
			c.p.u.consFail = nil
			if c.p.u.cons == CNum {
				c.r.report("E202", x, "a number type (Int Big Float Dec)", bad.String(), nil,
					"this needs a number type (Int Big Float Dec), got %s", bad.String())
			} else {
				c.r.report("E218", x, "an ordered type (a number, Str, Bool or payload-free enum)", bad.String(), nil,
					"this needs an ordered type, but %s has no order", bad.String())
			}
			return
		}
		c.mismatch(x, got, want, "")
		return
	}
	c.effFlow(x, got, want)
	c.refineFlow(x, got, want)
}

func (c *fnCtx) refineFlow(x ast.Expr, got, want *Type) {
	w, g := resolve(want), resolve(got)
	if w.Kind == KErr || g.Kind == KErr || g.Kind == KNever {
		return
	}
	need := false
	if len(w.Refine) > 0 {
		cv := c.constOf(x)
		known := cv != nil
		for _, p := range w.Refine {
			if cv != nil {
				ok, k := p.holds(cv)
				if k && !ok {
					c.r.report("E204", x, typeString(w, c.m.name), constText(cv, c.r.src(x)), nil,
						"value %s violates the refinement %s", constText(cv, c.r.src(x)), predsText([]*Pred{p}))
					return
				}
				if !k {
					known = false
				}
			}
		}
		if !known {
			for _, p := range w.Refine {
				if !implies(g.Refine, p) {
					need = true
				}
			}
		}
	}
	if !need && nestedNeeds(g, w, 0) {
		need = true
	}
	if need {
		c.info.Checks[x] = deep(want)
	}
}

// nestedNeeds reports whether a refinement inside want (a list element, a map value, a type
// argument) is not implied by the same place in got.
func nestedNeeds(g, w *Type, depth int) bool {
	g, w = resolve(g), resolve(w)
	if depth > 20 || g.Kind != w.Kind || w.Kind == KFn || len(g.Args) != len(w.Args) {
		return false
	}
	for i := range w.Args {
		wa, ga := resolve(w.Args[i]), resolve(g.Args[i])
		for _, p := range wa.Refine {
			if !implies(ga.Refine, p) {
				return true
			}
		}
		if nestedNeeds(ga, wa, depth+1) {
			return true
		}
	}
	return false
}

func constText(v *constVal, src string) string {
	switch {
	case v.num != nil:
		if v.num.IsInt() {
			return v.num.Num().String()
		}
		return v.num.FloatString(6)
	case v.str != nil:
		return fmt.Sprintf("%q", *v.str)
	}
	return src
}

// constOf folds a constant expression: number literals, unary minus, + - * of constants, strings
// without interpolation, and the length of list and map literals.
func (c *fnCtx) constOf(x ast.Expr) *constVal {
	switch x := x.(type) {
	case *ast.Paren:
		return c.constOf(x.X)
	case *ast.BasicLit:
		switch x.Kind {
		case ast.LitInt, ast.LitBig, ast.LitFloat, ast.LitDec:
			if n := parseNum(x.Raw); n != nil {
				return &constVal{num: n, isLit: true}
			}
		}
	case *ast.Unary:
		if x.Op == "-" {
			if v := c.constOf(x.X); v != nil && v.num != nil {
				return &constVal{num: new(big.Rat).Neg(v.num), isLit: v.isLit}
			}
		}
	case *ast.Binary:
		a, b := c.constOf(x.X), c.constOf(x.Y)
		if a == nil || b == nil || a.num == nil || b.num == nil {
			return nil
		}
		r := new(big.Rat)
		switch x.Op {
		case "+":
			r.Add(a.num, b.num)
		case "-":
			r.Sub(a.num, b.num)
		case "*":
			r.Mul(a.num, b.num)
		default:
			return nil
		}
		return &constVal{num: r}
	case *ast.StrLit:
		if s, ok := strValue(x); ok {
			return &constVal{str: &s, isLit: true}
		}
	case *ast.ListLit:
		return &constVal{n: len(x.Elems), hasN: true, isLit: true}
	case *ast.MapLit:
		return &constVal{n: len(x.Entries), hasN: true, isLit: true}
	}
	return nil
}

// convName gives the prelude conversion from got to want, if there is one.
func convName(got, want *Type) string {
	g, w := resolve(got), resolve(want)
	if !isNumeric(g.Kind) && g.Kind != KStr && g.Kind != KBool {
		return ""
	}
	switch w.Kind {
	case KFloat:
		if isNumeric(g.Kind) {
			return "float"
		}
	case KInt:
		if isNumeric(g.Kind) {
			return "int"
		}
	case KDec:
		if isNumeric(g.Kind) {
			return "dec"
		}
	case KBig:
		if isNumeric(g.Kind) {
			return "big"
		}
	case KStr:
		return "str"
	}
	return ""
}

// mismatch reports E202 with a conversion fix where one is mechanical.
func (c *fnCtx) mismatch(x ast.Expr, got, want *Type, why string) {
	if isErr(got) || isErr(want) {
		return
	}
	ws, gs := typeString(want, c.m.name), typeString(got, c.m.name)
	msg := "type mismatch: expected " + ws + ", got " + gs
	if why != "" {
		msg = why + ": expected " + ws + ", got " + gs
	}
	var fix []diag.FixOp
	if conv := convName(got, want); conv != "" {
		src := c.r.src(x)
		repl := conv + "(" + src + ")"
		if l, ok := ast.Expr(x).(*ast.BasicLit); ok && l.Kind == ast.LitInt && !strings.HasPrefix(l.Raw, "0x") {
			switch conv {
			case "float":
				repl = l.Raw + ".0"
			case "dec":
				repl = l.Raw + "d"
			case "big":
				repl = l.Raw + "n"
			case "str":
				repl = `"` + l.Raw + `"`
			}
		}
		fix = c.r.fixReplace(x, repl)
		msg += " (no implicit conversions: write " + repl + ")"
	}
	c.r.report("E202", x, strip(want).String(), strip(got).String(), fix, "%s", msg)
}

// infer computes the type of x. hint is the expected type, when known; it guides lambdas, empty
// collections and cases, but the caller still checks the result against it.
func (c *fnCtx) infer(x ast.Expr, hint *Type) *Type {
	return c.record(x, c.infer1(x, hint))
}

func (c *fnCtx) infer1(x ast.Expr, hint *Type) *Type {
	switch x := x.(type) {
	case *ast.Ident:
		return c.ident(x, hint)
	case *ast.BasicLit:
		switch x.Kind {
		case ast.LitInt:
			return tInt
		case ast.LitBig:
			return tBig
		case ast.LitFloat:
			return tFloat
		case ast.LitDec:
			return tDec
		case ast.LitBool:
			return tBool
		}
		return tUnit
	case *ast.StrLit:
		for _, p := range x.Parts {
			if p.X != nil {
				c.infer(p.X, nil)
			}
		}
		return tStr
	case *ast.Paren:
		return c.infer(x.X, hint)
	case *ast.Unary:
		if x.Op == "not" {
			c.expect(x.X, tBool)
			return tBool
		}
		t := c.infer(x.X, numHint(hint))
		if k := resolve(t).Kind; !isNumeric(k) && k != KErr && k != KVar {
			c.r.report("E202", x, "a number", t.String(), nil, "unary - needs a number, got %s", t.String())
			return tErr
		}
		return strip(t)
	case *ast.Binary:
		return c.binary(x, hint)
	case *ast.Is:
		return c.isExpr(x)
	case *ast.Pipe:
		return c.pipe(x, hint)
	case *ast.Call:
		return c.callExpr(x, hint)
	case *ast.Selector:
		return c.selector(x, hint)
	case *ast.Try:
		return c.try(x)
	case *ast.ListLit:
		return c.listLit(x, hint)
	case *ast.MapLit:
		return c.mapLit(x, hint)
	case *ast.Shorthand:
		return c.shorthand(x, hint)
	case *ast.RecordLit:
		return c.recordLit(x, hint)
	case *ast.Table:
		return c.table(x)
	case *ast.CaseLit:
		return c.caseLit(x, hint)
	case *ast.AllCases:
		td := c.enumDecl(x, x.Module, x.Enum)
		if td == nil {
			return tErr
		}
		if !td.payloadFree() {
			c.r.report("E202", x, "an enum without payloads", td.Name, nil, "%s.all needs an enum whose cases have no payload", td.Name)
			return tErr
		}
		return listOf(c.enumType(td, nil))
	case *ast.Lambda:
		return c.lambdaExpr(x, hint)
	case *ast.If:
		return c.ifExpr(x, hint, true)
	case *ast.Match:
		return c.matchExpr(x, hint, true)
	case *ast.Spawn:
		c.useEff(x, []string{"task"}, "spawn")
		c.spawn++
		var t *Type
		switch x.Call.(type) {
		case *ast.Call, *ast.Pipe:
			t = c.infer(x.Call, nil)
		default:
			c.infer(x.Call, nil)
			c.r.report("E202", x, "a call", "", nil, "spawn needs a function call: spawn f(x)")
			t = tErr
		}
		c.spawn--
		return &Type{Kind: KTask, Args: []*Type{strip(t)}}
	}
	return tErr
}

func numHint(h *Type) *Type {
	if h == nil {
		return nil
	}
	if r := resolve(h); isNumeric(r.Kind) {
		return strip(r)
	}
	return nil
}

func isFnLit(x ast.Expr) bool {
	switch x := x.(type) {
	case *ast.Lambda, *ast.Shorthand:
		return true
	case *ast.Paren:
		return isFnLit(x.X)
	}
	return false
}

// ---- names ----

func (c *fnCtx) ident(x *ast.Ident, hint *Type) *Type {
	if x.Name == "result" {
		if c.result != nil {
			return c.result
		}
		c.r.report("E403", x, "", "result", nil, "result is only defined inside an ens line")
		return tErr
	}
	if l := c.lookup(x.Name); l != nil {
		l.used = true
		if l.mutable && (c.lambda > 0 || c.spawn > 0) {
			what := "a lambda"
			if c.lambda == 0 {
				what = "a spawn argument"
			}
			c.r.report("E214", x, "", x.Name, nil, "%s refers to var %s; read it into a let first", what, x.Name)
			return l.typ
		}
		return l.typ
	}
	if sigs := c.fnsNamed(x.Name); len(sigs) > 0 {
		return c.fnValue(sigs[0])
	}
	if c.isModule(x.Name) {
		c.r.report("E202", x, "a value", x.Name, nil, "%s is a module, not a value: call one of its functions (%s.f(x))", x.Name, x.Name)
		return tErr
	}
	c.unknownName(x, x.Name)
	return tErr
}

func (c *fnCtx) unknownName(x ast.Node, name string) {
	var cands []string
	for s := c.sc; s != nil; s = s.parent {
		for n := range s.names {
			cands = append(cands, n)
		}
	}
	for n := range c.m.fns {
		cands = append(cands, n)
	}
	for n := range c.p.prelude.fns {
		if !strings.Contains(n, ".") {
			cands = append(cands, n)
		}
	}
	if best := closest(name, cands); best != "" {
		c.r.report("E201", x, best, name, c.r.fixReplace(x, best), "unknown name %s (did you mean %s?)", name, best)
		return
	}
	c.r.report("E201", x, "", name, nil, "unknown name %s", name)
}

func (c *fnCtx) fnsNamed(name string) []*FnSig {
	if s := c.m.fns[name]; len(s) > 0 {
		return s
	}
	return c.p.prelude.fns[name]
}

func (c *fnCtx) isModule(name string) bool {
	if c.lookup(name) != nil {
		return false
	}
	return preludeModules[name] || c.m.uses[name] != nil
}

// moduleFns finds mod.name: a prelude module function or a public function of a used module.
func (c *fnCtx) moduleFns(at ast.Node, mod, name string) []*FnSig {
	if dep := c.m.uses[mod]; dep != nil {
		s := dep.fns[name]
		if len(s) == 0 {
			c.r.report("E201", at, "", mod+"."+name, nil, "module %s has no function %s", mod, name)
			return nil
		}
		if s[0].Private {
			c.r.report("E201", at, "", mod+"."+name, nil, "%s.%s is private to module %s", mod, name, mod)
			return nil
		}
		return s
	}
	s := c.p.prelude.fns[mod+"."+name]
	if len(s) == 0 {
		var cands []string
		for n := range c.p.prelude.fns {
			if strings.HasPrefix(n, mod+".") {
				cands = append(cands, strings.TrimPrefix(n, mod+"."))
			}
		}
		sort.Strings(cands)
		c.r.report("E201", at, strings.Join(cands, " "), mod+"."+name, nil, "module %s has no function %s", mod, name)
	}
	return s
}

func (c *fnCtx) instantiate(sig *FnSig) ([]*Type, *Type) {
	if len(sig.TParams) == 0 {
		return sig.Params, sig.Ret
	}
	sub := map[string]*Type{}
	for _, t := range sig.TParams {
		sub[t] = c.p.u.fresh(sig.Cons[t])
	}
	ps := make([]*Type, len(sig.Params))
	for i, p := range sig.Params {
		ps[i] = subst(p, sub)
	}
	return ps, subst(sig.Ret, sub)
}

func (c *fnCtx) fnValue(sig *FnSig) *Type {
	ps, ret := c.instantiate(sig)
	return &Type{Kind: KFn, Args: ps, Ret: ret, Effects: sig.Effects}
}

// ---- calls and pipes ----

func (c *fnCtx) callExpr(x *ast.Call, hint *Type) *Type {
	switch fn := x.Fn.(type) {
	case *ast.Ident:
		if c.lookup(fn.Name) == nil && fn.Name != "result" {
			if sigs := c.fnsNamed(fn.Name); len(sigs) > 0 {
				return c.call(x, fn.Name, sigs, nil, nil, x.Args)
			}
		}
	case *ast.Selector:
		if id, ok := fn.X.(*ast.Ident); ok && c.isModule(id.Name) {
			sigs := c.moduleFns(fn, id.Name, fn.Name)
			if sigs == nil {
				c.inferAll(x.Args)
				return tErr
			}
			return c.call(x, id.Name+"."+fn.Name, sigs, nil, nil, x.Args)
		}
	}
	if sel, ok := x.Fn.(*ast.Selector); ok && len(c.fnsNamed(sel.Name)) > 0 {
		// method-call style xs.map(f): Beak has no methods; suggest the pipe xs|>map(f)
		if xt := resolve(c.infer(sel.X, nil)); !hasField(xt, sel.Name) {
			c.inferAll(x.Args)
			var args []string
			for _, a := range x.Args {
				args = append(args, c.r.src(a))
			}
			repl := c.r.src(sel.X) + "|>" + sel.Name
			if len(args) > 0 {
				repl += "(" + strings.Join(args, ",") + ")"
			}
			if xt.Kind != KErr {
				c.r.report("E206", sel, repl, "."+sel.Name+"(...)", c.r.fixReplace(x, repl),
					"%s has no method %s: Beak has functions, not methods; write %s", xt.String(), sel.Name, repl)
			}
			return tErr
		}
	}
	ft := resolve(c.infer(x.Fn, nil))
	switch ft.Kind {
	case KFn:
		if len(ft.Args) != len(x.Args) {
			c.inferAll(x.Args)
			c.r.report("E209", x, fmt.Sprint(len(ft.Args)), fmt.Sprint(len(x.Args)), nil,
				"this function takes %d argument(s), got %d", len(ft.Args), len(x.Args))
			return tErr
		}
		c.args(nil, nil, x.Args, ft.Args)
		c.useEff(x, ft.Effects, c.r.src(x.Fn))
		return ft.Ret
	case KErr:
		c.inferAll(x.Args)
		return tErr
	case KVar:
		c.inferAll(x.Args)
		c.r.report("E208", x.Fn, "a typed let", "", nil, "the type of this function is not known; give it with a typed let")
		return tErr
	}
	c.inferAll(x.Args)
	c.r.report("E202", x.Fn, "a function", ft.String(), nil, "%s is not a function", ft.String())
	return tErr
}

func (c *fnCtx) inferAll(xs []ast.Expr) {
	for _, a := range xs {
		c.infer(a, nil)
	}
}

func (c *fnCtx) pipe(x *ast.Pipe, hint *Type) *Type {
	xt := c.infer(x.X, nil)
	var t *Type
	name := x.Func
	if x.Module != "" {
		name = x.Module + "." + x.Func
	}
	if x.Module == "" && c.lookup(x.Func) != nil {
		l := c.lookup(x.Func)
		l.used = true
		ft := resolve(l.typ)
		if ft.Kind != KFn || len(ft.Args) != len(x.Args)+1 {
			if ft.Kind != KErr {
				c.r.report("E202", x, "a function of "+fmt.Sprint(len(x.Args)+1)+" argument(s)", ft.String(), nil, "%s cannot be called here", x.Func)
			}
			t = tErr
		} else {
			c.args(x.X, xt, x.Args, ft.Args)
			c.useEff(x, ft.Effects, x.Func)
			t = ft.Ret
		}
	} else {
		var sigs []*FnSig
		if x.Module != "" {
			if !c.isModule(x.Module) {
				c.r.report("E201", x, "", x.Module, nil, "unknown module %s", x.Module)
			} else {
				sigs = c.moduleFns(x, x.Module, x.Func)
			}
		} else {
			sigs = c.fnsNamed(x.Func)
			if len(sigs) == 0 {
				c.unknownPipe(x)
			}
		}
		if len(sigs) == 0 {
			c.inferAll(x.Args)
			t = tErr
		} else {
			t = c.call(x, name, sigs, x.X, xt, x.Args)
		}
	}
	if x.Try {
		return c.tryType(x, t)
	}
	return t
}

func (c *fnCtx) unknownPipe(x *ast.Pipe) {
	var cands []string
	for n := range c.m.fns {
		cands = append(cands, n)
	}
	for n := range c.p.prelude.fns {
		cands = append(cands, n)
	}
	if best := closest(x.Func, cands); best != "" {
		c.r.report("E201", x, best, x.Func, c.r.fixReplace(x, strings.Replace(c.r.src(x), x.Func, best, 1)),
			"unknown function %s (did you mean %s?)", x.Func, best)
		return
	}
	c.r.report("E201", x, "", x.Func, nil, "unknown function %s", x.Func)
}

// call checks a call of a named function (with overloads). pre and preT are the piped value of
// x|>f(args), already inferred.
func (c *fnCtx) call(node ast.Expr, name string, sigs []*FnSig, pre ast.Expr, preT *Type, args []ast.Expr) *Type {
	n := len(args)
	if preT != nil {
		n++
	}
	var cands []*FnSig
	arities := map[int]bool{}
	for _, s := range sigs {
		arities[len(s.Params)] = true
		if len(s.Params) == n {
			cands = append(cands, s)
		}
	}
	if len(cands) == 0 {
		c.inferAll(args)
		var as []string
		for a := range arities {
			as = append(as, fmt.Sprint(a))
		}
		sort.Strings(as)
		c.r.report("E209", node, strings.Join(as, " or "), fmt.Sprint(n), nil,
			"%s takes %s argument(s), got %d", name, strings.Join(as, " or "), n)
		return tErr
	}
	sig := cands[0]
	var firstT *Type
	if len(cands) > 1 {
		firstT = preT
		if firstT == nil {
			firstT = c.infer(args[0], nil)
		}
		sig = pickOverload(cands, firstT)
	}
	ps, ret := c.instantiate(sig)
	all := args
	if pre != nil {
		all = append([]ast.Expr{pre}, args...)
	}
	if sig.Module == "" && sig.Name == "matches" && len(all) == 2 {
		c.checkPattern(all[1])
	}
	hof := sig.Module == "" && hasFnParam(sig)
	if hof {
		// a prelude higher-order function has the effects of its function argument
		if c.noEffFlow == nil {
			c.noEffFlow = map[ast.Expr]bool{}
		}
		for _, a := range all {
			c.noEffFlow[a] = true
		}
	}
	if preT != nil {
		c.flow(pre, preT, ps[0])
		c.args(nil, nil, args, ps[1:])
	} else if firstT != nil {
		c.flow(args[0], firstT, ps[0])
		c.args(nil, nil, args[1:], ps[1:])
	} else {
		c.args(nil, nil, args, ps)
	}
	c.useEff(node, sig.Effects, name)
	if hof {
		for i, a := range all {
			if i < len(ps) && resolve(ps[i]).Kind == KFn && !isFnLit(a) {
				if at := resolve(c.info.Types[a]); at != nil && at.Kind == KFn {
					c.useEff(a, at.Effects, c.r.src(a))
				}
			}
		}
	}
	return ret
}

func hasFnParam(sig *FnSig) bool {
	for _, p := range sig.Params {
		if resolve(p).Kind == KFn {
			return true
		}
	}
	return false
}

// args checks arguments against parameter types: plain arguments first, then lambdas, so a
// lambda's parameter types are known from the other arguments (local inference).
func (c *fnCtx) args(pre ast.Expr, preT *Type, args []ast.Expr, ps []*Type) {
	if preT != nil {
		c.flow(pre, preT, ps[0])
		ps = ps[1:]
	}
	for i, a := range args {
		if i < len(ps) && !isFnLit(a) {
			c.expect(a, ps[i])
		}
	}
	for i, a := range args {
		if i < len(ps) && isFnLit(a) {
			c.expect(a, ps[i])
		}
	}
}

func pickOverload(cands []*FnSig, first *Type) *FnSig {
	f := resolve(first)
	if f.Kind == KVar || f.Kind == KErr {
		return cands[0]
	}
	for _, s := range cands {
		p := resolve(s.Params[0])
		if p.Kind == f.Kind && (p.Kind != KNamed || p.Decl == f.Decl) {
			return s
		}
	}
	return cands[0]
}

// ---- fields ----

func (c *fnCtx) selector(x *ast.Selector, hint *Type) *Type {
	if id, ok := x.X.(*ast.Ident); ok && c.isModule(id.Name) {
		sigs := c.moduleFns(x, id.Name, x.Name)
		if sigs == nil {
			return tErr
		}
		return c.fnValue(sigs[0])
	}
	t := c.infer(x.X, nil)
	return c.field(x, t, x.Name)
}

func (c *fnCtx) field(at ast.Node, t *Type, name string) *Type {
	t = resolve(t)
	switch t.Kind {
	case KErr:
		return tErr
	case KVar:
		c.r.report("E208", at, "a typed let", "", nil, "the type of this value is not known yet, so .%s cannot be looked up; give it with a typed let", name)
		return tErr
	case KNamed:
		d := t.Decl
		if d.Enum {
			if name == "name" {
				return tStr
			}
			var ft *Type
			for _, cs := range d.Cases {
				var f *FieldInfo
				for _, cf := range cs.Fields {
					if cf.Name == name {
						f = cf
					}
				}
				if f == nil || (ft != nil && f.Type.String() != ft.String()) {
					c.r.report("E206", at, "", name, nil, "field %s is not in every case of %s with the same type", name, d.Name)
					return tErr
				}
				ft = f.Type
			}
			if ft == nil {
				c.r.report("E206", at, "", name, nil, "%s has no field %s", d.Name, name)
				return tErr
			}
			return subst(ft, declArgs(t))
		}
		if f := d.field(name); f != nil {
			return subst(f.Type, declArgs(t))
		}
		var cands []string
		for _, f := range d.Fields {
			cands = append(cands, f.Name)
		}
		if best := closest(name, cands); best != "" {
			src := c.r.src(at)
			var fix []diag.FixOp
			if strings.HasSuffix(src, "."+name) {
				fix = c.r.fixReplace(at, strings.TrimSuffix(src, name)+best)
			}
			c.r.report("E206", at, best, name, fix, "%s has no field %s (did you mean %s?)", d.Name, name, best)
		} else {
			c.r.report("E206", at, strings.Join(cands, " "), name, nil, "%s has no field %s", d.Name, name)
		}
		return tErr
	}
	if len(c.fnsNamed(name)) > 0 {
		if sel, ok := at.(*ast.Selector); ok {
			repl := c.r.src(sel.X) + "|>" + name
			c.r.report("E206", at, repl, "."+name, c.r.fixReplace(at, repl),
				"%s has no field %s: Beak has functions, not methods; write %s", t.String(), name, repl)
			return tErr
		}
	}
	c.r.report("E206", at, "", name, nil, "%s has no fields (.%s)", t.String(), name)
	return tErr
}

// hasField reports whether a value of type t has a field of that name.
func hasField(t *Type, name string) bool {
	t = resolve(t)
	if t.Kind != KNamed {
		return false
	}
	if t.Decl.Enum {
		return name == "name" || (len(t.Decl.Cases) > 0 && t.Decl.Cases[0].fieldNamed(name) != nil)
	}
	return t.Decl.field(name) != nil
}

// ---- operators ----

func (c *fnCtx) binary(x *ast.Binary, hint *Type) *Type {
	switch x.Op {
	case "and", "or":
		c.expect(x.X, tBool)
		c.expect(x.Y, tBool)
		return tBool
	case "in":
		ct := resolve(c.infer(x.Y, nil))
		switch ct.Kind {
		case KList:
			c.expect(x.X, ct.Args[0])
		case KMap:
			c.expect(x.X, ct.Args[0])
		case KStr:
			c.expect(x.X, tStr)
		case KErr:
			c.infer(x.X, nil)
		case KVar:
			c.infer(x.X, nil)
			c.r.report("E208", x.Y, "a typed let", "", nil, "the type of this collection is not known yet; give it with a typed let")
		default:
			c.infer(x.X, nil)
			c.r.report("E202", x.Y, "List, Map or Str", ct.String(), nil, "in needs a List, a Map or a Str, got %s", ct.String())
		}
		return tBool
	}
	arith := x.Op == "+" || x.Op == "-" || x.Op == "*" || x.Op == "/" || x.Op == "%"
	var xt *Type
	if arith {
		xt = c.infer(x.X, numHint(hint))
	} else {
		xt = c.infer(x.X, nil)
	}
	yt := c.infer(x.Y, strip(xt))
	if isErr(xt) || isErr(yt) {
		c.p.u.unify(xt, yt)
		if arith {
			return strip(xt)
		}
		return tBool
	}
	if !c.p.u.unify(xt, yt) {
		why := "both sides of " + x.Op + " must have the same type"
		if x.Op == "+" && (resolve(xt).Kind == KStr || resolve(yt).Kind == KStr) {
			why += " (to join text with a value, use interpolation \"{a}{b}\" or str(x))"
		}
		if rx, ry := resolve(xt), resolve(yt); rx.Kind == KInt && (ry.Kind == KFloat || ry.Kind == KDec || ry.Kind == KBig) {
			c.mismatch(x.X, xt, strip(yt), why)
		} else {
			c.mismatch(x.Y, yt, strip(xt), why)
		}
		if arith {
			return tErr
		}
		return tBool
	}
	r := resolve(xt)
	if !arith {
		if x.Op == "==" || x.Op == "!=" {
			if b := noEquality(r); b != nil {
				c.r.report("E218", x, "", b.String(), nil, "%s has no equality (Fn, Chan and Task values cannot be compared)", r.String())
			}
		} else if !ordered(r) {
			c.r.report("E218", x, "a number, Str, Bool or payload-free enum", r.String(), nil, "%s has no order, so %s is not defined on it", r.String(), x.Op)
		}
		return tBool
	}
	switch {
	case r.Kind == KVar:
	case x.Op == "+" && r.Kind == KList:
	case x.Op == "+" && r.Kind == KStr:
	case !isNumeric(r.Kind):
		c.r.report("E202", x, "a number", r.String(), nil, "%s needs numbers, got %s", x.Op, r.String())
		return tErr
	case x.Op == "/" && r.Kind == KDec:
		c.r.report("E202", x, "div(a,b,places)", "/", nil, "Dec has no /: use div(a,b,places), which rounds half to even")
		return tErr
	}
	return strip(r)
}

func (c *fnCtx) isExpr(x *ast.Is) *Type {
	t := resolve(c.infer(x.X, nil))
	if t.Kind == KErr {
		return tBool
	}
	if t.Kind != KNamed || !t.Decl.Enum {
		c.r.report("E202", x.X, "an enum value", t.String(), nil, "is needs an enum value, got %s", t.String())
		return tBool
	}
	ci := c.resolveCase(x, nil, x.Enum, x.Case, t)
	if ci != nil && ci.Enum != t.Decl {
		c.r.report("E202", x, t.Decl.Name, ci.Enum.Name, nil, "%s is not a case of %s", x.Case, t.Decl.Name)
	}
	return tBool
}

func (c *fnCtx) try(x *ast.Try) *Type {
	return c.tryType(x, c.infer(x.X, nil))
}

// tryType types x? on a value of type t (grammar 4.5): Opt in a function returning Opt, Result
// in a function returning Result with the same error type (E212).
func (c *fnCtx) tryType(x ast.Expr, t *Type) *Type {
	t = resolve(t)
	if t.Kind == KErr {
		return tErr
	}
	fam := ""
	if t.Kind == KNamed && t.Decl.Module == "" && (t.Decl.Name == "Opt" || t.Decl.Name == "Result") {
		fam = t.Decl.Name
	}
	if fam == "" {
		c.r.report("E202", x, "Opt or Result", t.String(), nil, "? needs an Opt or a Result, got %s", t.String())
		return tErr
	}
	if c.ret == nil || c.lambda > 0 {
		where := "an example or spec"
		if c.lambda > 0 {
			where = "a lambda"
		}
		c.r.report("E212", x, "", "", nil, "? cannot be used in %s: it returns from the enclosing function", where)
		return t.Args[0]
	}
	rt := resolve(c.ret)
	if rt.Kind != KNamed || rt.Decl != t.Decl {
		c.r.report("E212", x, fam+"<...>", rt.String(), nil, "? on %s needs a function returning %s, but this one returns %s", t.String(), fam, rt.String())
		return t.Args[0]
	}
	if fam == "Result" && !c.p.u.unify(t.Args[1], rt.Args[1]) {
		c.r.report("E212", x, typeString(rt.Args[1], c.m.name), typeString(t.Args[1], c.m.name), nil,
			"? passes on the error type %s, but the function's error type is %s", t.Args[1].String(), rt.Args[1].String())
	}
	return t.Args[0]
}

// ---- literals ----

func elemHint(h *Type, k Kind, i int) *Type {
	if h == nil {
		return nil
	}
	r := resolve(h)
	if r.Kind != k || len(r.Args) <= i {
		return nil
	}
	return r.Args[i]
}

func (c *fnCtx) listLit(x *ast.ListLit, hint *Type) *Type {
	eh := elemHint(hint, KList, 0)
	if eh != nil {
		for _, e := range x.Elems {
			c.expect(e, eh)
		}
		return listOf(eh)
	}
	if len(x.Elems) == 0 {
		return listOf(c.p.u.fresh(CAny))
	}
	et := strip(c.infer(x.Elems[0], nil))
	for _, e := range x.Elems[1:] {
		c.expect(e, et)
	}
	return listOf(et)
}

func (c *fnCtx) mapLit(x *ast.MapLit, hint *Type) *Type {
	kh, vh := elemHint(hint, KMap, 0), elemHint(hint, KMap, 1)
	var kt, vt *Type
	if kh != nil && vh != nil {
		kt, vt = kh, vh
		for _, e := range x.Entries {
			c.expect(e.Key, kt)
			c.expect(e.Value, vt)
		}
	} else if len(x.Entries) == 0 {
		return mapOf(c.p.u.fresh(COrd), c.p.u.fresh(CAny))
	} else {
		kt = strip(c.infer(x.Entries[0].Key, nil))
		vt = strip(c.infer(x.Entries[0].Value, nil))
		for i, e := range x.Entries {
			if i > 0 {
				c.expect(e.Key, kt)
				c.expect(e.Value, vt)
			}
		}
	}
	if k := resolve(kt); !ordered(k) && k.Kind != KParam {
		c.r.report("E218", x, "an ordered key type", k.String(), nil, "map key type %s has no order", k.String())
	}
	return mapOf(kt, vt)
}

func (c *fnCtx) lambdaExpr(x *ast.Lambda, hint *Type) *Type {
	var ps []*Type
	var ret *Type
	if h := resolve(hint); h != nil && h.Kind == KFn {
		if len(h.Args) != len(x.Params) {
			c.r.report("E209", x, fmt.Sprintf("%d parameter(s)", len(h.Args)), fmt.Sprint(len(x.Params)), nil,
				"this lambda takes %d parameter(s), but %d are expected here", len(x.Params), len(h.Args))
			return tErr
		}
		ps = h.Args
		ret = h.Ret
	} else {
		for range x.Params {
			ps = append(ps, c.p.u.fresh(CAny))
		}
	}
	c.open()
	for i, n := range x.Params {
		c.bind(n, ps[i], "lambda", false, x)
	}
	c.lambda++
	effs := map[string]bool{}
	c.lamEffs = append(c.lamEffs, effs)
	var bt *Type
	if ret != nil {
		bt = c.expect(x.Body, ret)
	} else {
		bt = c.infer(x.Body, nil)
	}
	c.lamEffs = c.lamEffs[:len(c.lamEffs)-1]
	c.lambda--
	c.shut()
	if ret == nil {
		ret = strip(bt)
	}
	var es []string
	for e := range effs {
		es = append(es, e)
	}
	return &Type{Kind: KFn, Args: ps, Ret: ret, Effects: sortedNorm(es)}
}

func (c *fnCtx) shorthand(x *ast.Shorthand, hint *Type) *Type {
	h := resolve(hint)
	if h == nil || h.Kind != KFn || len(h.Args) != 1 || resolve(h.Args[0]).Kind == KVar {
		c.r.report("E208", x, "x=>x."+strings.Join(x.Path, "."), "", nil,
			"the type of .%s's value is not known here; write a lambda with a known type", strings.Join(x.Path, "."))
		return tErr
	}
	t := h.Args[0]
	for _, f := range x.Path {
		t = c.field(x, t, f)
	}
	return &Type{Kind: KFn, Args: h.Args, Ret: strip(t)}
}

// recordDecl finds a record type by name (with an optional module qualifier).
func (c *fnCtx) typeDecl(at ast.Node, modX ast.Expr, name string) (*TypeDecl, *Type) {
	m := c.m
	if modX != nil {
		id, ok := modX.(*ast.Ident)
		if !ok || c.m.uses[id.Name] == nil {
			c.r.report("E201", at, "", c.r.src(modX), nil, "unknown module %s (add a use line)", c.r.src(modX))
			return nil, nil
		}
		m = c.m.uses[id.Name]
	}
	if td := m.types[name]; td != nil {
		return td, nil
	}
	if a := m.aliases[name]; a != nil {
		t := resolve(c.p.alias(c.r, m, a))
		if t.Kind == KNamed {
			return t.Decl, t
		}
		return nil, t
	}
	if td := c.p.prelude.types[name]; td != nil && modX == nil {
		return td, nil
	}
	var cands []string
	for n := range m.types {
		cands = append(cands, n)
	}
	for n := range c.p.prelude.types {
		cands = append(cands, n)
	}
	if best := closest(name, cands); best != "" {
		c.r.report("E201", at, best, name, c.r.fixReplaceName(at, name, best), "unknown type %s (did you mean %s?)", name, best)
	} else {
		c.r.report("E201", at, "", name, nil, "unknown type %s", name)
	}
	return nil, nil
}

// typeFor gives the type of a use of a generic declaration: the hint's arguments when the hint
// is the same type, else fresh variables.
func (c *fnCtx) enumType(td *TypeDecl, hint *Type) *Type {
	if h := resolve(hint); h != nil && h.Kind == KNamed && h.Decl == td {
		return strip(h)
	}
	var args []*Type
	for range td.Params {
		args = append(args, c.p.u.fresh(CAny))
	}
	return named(td, args...)
}

func (c *fnCtx) recordLit(x *ast.RecordLit, hint *Type) *Type {
	td, alias := c.typeDecl(x, x.Module, x.Type)
	if td == nil || td.Enum {
		if td != nil || (alias != nil && alias.Kind != KErr) {
			c.r.report("E202", x, "a record type", x.Type, nil, "%s is not a record type", x.Type)
		}
		for _, f := range x.Fields {
			if f.Value != nil {
				c.infer(f.Value, nil)
			}
		}
		return tErr
	}
	t := c.enumType(td, hint)
	if alias != nil {
		t = alias
	}
	args := declArgs(t)
	seen := map[string]bool{}
	var names []string
	for _, f := range td.Fields {
		names = append(names, f.Name)
	}
	for _, fi := range x.Fields {
		fd := td.field(fi.Name)
		if seen[fi.Name] {
			c.r.report("E207", fi, "", fi.Name, nil, "field %s is given twice", fi.Name)
			continue
		}
		seen[fi.Name] = true
		if fd == nil {
			if fi.Value != nil {
				c.infer(fi.Value, nil)
			}
			if best := closest(fi.Name, names); best != "" && !seen[best] {
				seen[best] = true
				c.r.report("E206", fi, best, fi.Name, c.r.fixReplaceName(fi, fi.Name, best), "%s has no field %s (did you mean %s?)", td.Name, fi.Name, best)
			} else {
				c.r.report("E206", fi, strings.Join(names, " "), fi.Name, nil, "%s has no field %s", td.Name, fi.Name)
			}
			continue
		}
		ft := subst(fd.Type, args)
		if fi.Value != nil {
			c.expect(fi.Value, ft)
		} else {
			id := &ast.Ident{Name: fi.Name}
			id.Sp = fi.Sp
			vt := c.ident(id, ft)
			c.flow(id, vt, ft)
		}
	}
	var missing []string
	for _, f := range td.Fields {
		if !seen[f.Name] {
			missing = append(missing, f.Name)
		}
	}
	if len(missing) > 0 {
		c.r.report("E205", x, strings.Join(names, ","), strings.Join(missing, ","), nil,
			"%s is missing field(s) %s", td.Name, strings.Join(missing, ", "))
	}
	return t
}

func (c *fnCtx) table(x *ast.Table) *Type {
	if !c.inTest {
		c.r.report("E216", x, "a given or expect line", "", nil, "a table is allowed only in given and expect lines")
	}
	td, _ := c.typeDecl(x, x.Module, x.Type)
	if td == nil || td.Enum {
		if td != nil {
			c.r.report("E202", x, "a record type", x.Type, nil, "%s is not a record type", x.Type)
		}
		return tErr
	}
	t := c.enumType(td, nil)
	args := declArgs(t)
	var cols []*Type
	seen := map[string]bool{}
	bad := false
	for _, col := range x.Cols {
		f := td.field(col)
		if f == nil || seen[col] {
			c.r.report("E215", x, c.fieldList(td), col, nil, "table header: %s is not a field of %s, or it is named twice", col, td.Name)
			bad = true
			cols = append(cols, tErr)
			continue
		}
		seen[col] = true
		cols = append(cols, subst(f.Type, args))
	}
	var missing []string
	for _, f := range td.Fields {
		if !seen[f.Name] {
			missing = append(missing, f.Name)
		}
	}
	if len(missing) > 0 && !bad {
		var fix []diag.FixOp
		c.r.report("E215", x, c.fieldList(td), strings.Join(x.Cols, ","), fix,
			"table header must name every field of %s; missing %s", td.Name, strings.Join(missing, ", "))
	}
	for _, row := range x.Rows {
		c.r.push(row)
		if len(row.Values) != len(cols) {
			c.r.report("E215", row, fmt.Sprintf("%d values", len(cols)), fmt.Sprint(len(row.Values)), nil,
				"this row has %d value(s), the header names %d", len(row.Values), len(cols))
			c.inferAll(row.Values)
		} else {
			for i, v := range row.Values {
				c.expect(v, cols[i])
			}
		}
		c.r.pop()
	}
	return listOf(t)
}

func (c *fnCtx) fieldList(td *TypeDecl) string {
	var names []string
	for _, f := range td.Fields {
		names = append(names, f.Name)
	}
	return td.Name + "[" + strings.Join(names, ",") + "]"
}

// ---- cases ----

// enumDecl finds an enum by [module.]Name.
func (c *fnCtx) enumDecl(at ast.Node, modX ast.Expr, name string) *TypeDecl {
	td, alias := c.typeDecl(at, modX, name)
	if td == nil {
		_ = alias
		return nil
	}
	if !td.Enum {
		c.r.report("E202", at, "an enum", name, nil, "%s is not an enum", name)
		return nil
	}
	return td
}

// resolveCase finds the case of [module.][Enum.]Name. A bare name must be unique among the
// visible cases, the prelude's Some None Ok Err included (E213).
func (c *fnCtx) resolveCase(at ast.Node, modX ast.Expr, enum, name string, hint *Type) *CaseInfo {
	if enum != "" {
		td := c.enumDecl(at, modX, enum)
		if td == nil {
			return nil
		}
		if ci := td.caseNamed(name); ci != nil {
			return ci
		}
		var names []string
		for _, cs := range td.Cases {
			names = append(names, cs.Name)
		}
		if best := closest(name, names); best != "" {
			c.r.report("E201", at, best, name, c.r.fixReplaceName(at, enum+"."+name, enum+"."+best), "enum %s has no case %s (did you mean %s?)", enum, name, best)
		} else {
			c.r.report("E201", at, strings.Join(names, " "), name, nil, "enum %s has no case %s", enum, name)
		}
		return nil
	}
	var cands []*CaseInfo
	m := c.m
	if modX != nil {
		id, ok := modX.(*ast.Ident)
		if !ok || c.m.uses[id.Name] == nil {
			c.r.report("E201", at, "", c.r.src(modX), nil, "unknown module %s (add a use line)", c.r.src(modX))
			return nil
		}
		m = c.m.uses[id.Name]
		cands = m.cases[name]
	} else {
		cands = append(append(cands, c.m.cases[name]...), c.p.prelude.cases[name]...)
	}
	switch len(cands) {
	case 1:
		return cands[0]
	case 0:
		var names []string
		for n := range m.cases {
			names = append(names, n)
		}
		for n := range c.p.prelude.cases {
			names = append(names, n)
		}
		if best := closest(name, names); best != "" {
			c.r.report("E201", at, best, name, c.r.fixReplaceName(at, name, best), "unknown case %s (did you mean %s?)", name, best)
		} else {
			c.r.report("E201", at, "", name, nil, "unknown case %s", name)
		}
		return nil
	}
	var enums []string
	var pick *CaseInfo
	h := resolve(hint)
	for _, ci := range cands {
		q := ci.Enum.qualName(c.m.name) + "." + name
		enums = append(enums, q)
		if h != nil && h.Kind == KNamed && h.Decl == ci.Enum {
			pick = ci
		}
	}
	var fix []diag.FixOp
	exp := strings.Join(enums, " or ")
	if pick != nil {
		q := pick.Enum.qualName(c.m.name) + "." + name
		fix = c.r.fixReplaceName(at, name, q)
		exp = q
	}
	c.r.report("E213", at, exp, name, fix, "case name %s is ambiguous: qualify it as %s", name, strings.Join(enums, " or "))
	return pick
}

func (c *fnCtx) caseLit(x *ast.CaseLit, hint *Type) *Type {
	ci := c.resolveCase(x, x.Module, x.Enum, x.Name, hint)
	if ci == nil {
		c.inferAll(x.Args)
		return tErr
	}
	t := c.enumType(ci.Enum, hint)
	args := declArgs(t)
	if len(ci.Fields) != len(x.Args) || (len(ci.Fields) > 0) != x.HasArgs {
		c.inferAll(x.Args)
		c.r.report("E209", x, c.caseShape(ci), fmt.Sprintf("%d value(s)", len(x.Args)), nil,
			"%s takes %d value(s), got %d", ci.Name, len(ci.Fields), len(x.Args))
		return t
	}
	for i, a := range x.Args {
		c.expect(a, subst(ci.Fields[i].Type, args))
	}
	return t
}

func (c *fnCtx) caseShape(ci *CaseInfo) string {
	if len(ci.Fields) == 0 {
		return ci.Name
	}
	var fs []string
	for _, f := range ci.Fields {
		fs = append(fs, f.Name+":"+typeString(f.Type, c.m.name))
	}
	return ci.Name + "(" + strings.Join(fs, ",") + ")"
}

// checkPattern reports E223 for a regex that is a string literal and is not in the portable
// dialect or does not compile; a computed pattern keeps the runtime rule (never matches).
func (c *fnCtx) checkPattern(arg ast.Expr) {
	sl, _ := arg.(*ast.StrLit)
	if sl == nil {
		return
	}
	if pat, ok := strValue(sl); ok {
		if msg := patternProblem(pat); msg != "" {
			c.r.report("E223", sl, "a pattern in the portable regex dialect", pat, nil, "%s", msg)
		}
	}
}
