package golang

import (
	"strconv"
	"strings"

	"github.com/jhalek90/beak/internal/ir"
)

// Expressions keep the IR's evaluation order: Go evaluates calls, receives and composite literal
// elements left to right, and every operation that could trap or have an effect is a call.

// paren wraps s in parentheses unless it is already one unit.
func paren(s string) string {
	if isUnit(s) {
		return s
	}
	return "(" + s + ")"
}

// bare drops one pair of parentheses that encloses the whole expression.
func bare(s string) string {
	if len(s) >= 2 && s[0] == '(' && s[len(s)-1] == ')' && closesAt(s, 0) == len(s)-1 {
		return s[1 : len(s)-1]
	}
	return s
}

func closesAt(s string, open int) int {
	depth := 0
	inStr := byte(0)
	for i := open; i < len(s); i++ {
		c := s[i]
		if inStr != 0 {
			if c == '\\' && inStr == '"' {
				i++
				continue
			}
			if c == inStr {
				inStr = 0
			}
			continue
		}
		switch c {
		case '"', '`', '\'':
			inStr = c
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// isUnit reports whether s needs no parentheses as an operand: a name, selector, call, literal
// or a fully parenthesized expression.
func isUnit(s string) bool {
	if s == "" {
		return true
	}
	if s[0] == '(' && closesAt(s, 0) == len(s)-1 {
		return true
	}
	depth := 0
	inStr := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inStr != 0 {
			if c == '\\' && inStr == '"' {
				i++
				continue
			}
			if c == inStr {
				inStr = 0
			}
			continue
		}
		switch c {
		case '"', '`', '\'':
			inStr = c
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case ' ', '!', '-', '+', '*', '/', '%', '<', '>', '=', '&', '|', '^', '\n':
			if depth == 0 {
				if c == '-' && i == 0 && len(s) > 1 && s[1] >= '0' && s[1] <= '9' {
					return false
				}
				return false
			}
		}
	}
	return true
}

// expr renders e so that its Go type is exactly the Go type of its Beak type (Int literals are
// written int64(n) where Go would otherwise give them type int).
func (w *writer) expr(e ir.Expr) string { return w.expr1(e, false) }

// ctx renders e where the Go context fixes its type (assignment, return, an int64 parameter),
// so literals stay untyped constants.
func (w *writer) ctx(e ir.Expr) string { return bare(w.expr1(e, true)) }

// typed renders e as a value of the Go type of t.
func (w *writer) typed(e ir.Expr, t *ir.Type) string { return bare(w.expr1(e, false)) }

func (w *writer) typedCtx(e ir.Expr, t *ir.Type) string {
	// `x?` lowers to a return of None/Err typed by the operand; Go needs the function's type.
	if c, ok := e.(*ir.CaseLit); ok && t != nil && t.Kind == ir.TNamed && c.T.Kind == ir.TNamed &&
		t.Module == c.T.Module && t.Name == c.T.Name && typeKey(t) != typeKey(c.T) {
		cc := *c
		cc.T = t
		e = &cc
	}
	return bare(w.expr1(e, true))
}

func (w *writer) args(xs []ir.Expr, ctx bool) string {
	var out []string
	for _, x := range xs {
		out = append(out, bare(w.expr1(x, ctx)))
	}
	return strings.Join(out, ", ")
}

func (w *writer) expr1(e ir.Expr, ctx bool) string {
	rt := w.mg.rt
	switch e := e.(type) {
	case *ir.Lit:
		return w.lit(e, ctx)
	case *ir.Local:
		return w.local(e.Name)
	case *ir.FuncRef:
		return w.funcRef(e.Module, e.Name, e.T)
	case *ir.PreludeRef:
		return w.preludeRef(e)
	case *ir.Unary:
		return w.unary(e)
	case *ir.Binary:
		return w.binary(e)
	case *ir.Cond:
		t := w.mg.goType(e.T)
		return "func() " + t + " {\n\tif " + bare(w.expr(e.C)) + " {\n\t\treturn " + w.ctx(e.Th) + "\n\t}\n\treturn " + w.ctx(e.El) + "\n}()"
	case *ir.Call:
		mod := e.Module
		if mod == "" {
			mod = w.mg.m.Name
		}
		f := w.mg.g.funcs[mod+"."+e.Name]
		if f == nil {
			fail("unknown function %s.%s", mod, e.Name)
		}
		fn := w.funcRef(e.Module, e.Name, nil)
		if len(f.TParams) > 0 {
			var argTs []*ir.Type
			for _, a := range e.Args {
				argTs = append(argTs, a.TypeOf())
			}
			fn += w.typeArgs(f, argTs, e.T)
		}
		return fn + "(" + w.args(e.Args, len(f.TParams) == 0) + ")"
	case *ir.CallValue:
		fn := w.expr(e.Fn)
		if !isUnit(fn) || strings.HasPrefix(fn, "func(") {
			fn = "(" + fn + ")"
		}
		return fn + "(" + w.args(e.Args, true) + ")"
	case *ir.Prim:
		return w.prim(e)
	case *ir.GetField:
		return w.getField(e)
	case *ir.CaseName:
		return rt() + "CaseName(" + bare(w.expr(e.X)) + ")"
	case *ir.IsCase:
		x := w.expr(e.X)
		if e.Enum.Module == "" {
			switch e.Case {
			case "Some", "Ok":
				return paren(x) + ".Ok"
			default:
				return "!" + paren(x) + ".Ok"
			}
		}
		return rt() + "Is[" + w.mg.namedType(e.Enum, e.Case) + "](" + bare(x) + ")"
	case *ir.ListLit:
		return w.mg.goType(e.T) + "{" + w.args(e.Elems, true) + "}"
	case *ir.MapLit:
		mt := e.T
		k, v := w.mg.goType(mt.Args[0]), w.mg.goType(mt.Args[1])
		if len(e.Keys) == 0 {
			return rt() + "Map[" + k + ", " + v + "]{}"
		}
		var es []string
		for i := range e.Keys {
			es = append(es, rt()+"Entry["+k+", "+v+"]{Key: "+w.ctx(e.Keys[i])+", Value: "+w.ctx(e.Vals[i])+"}")
		}
		return rt() + "MapOf(" + strings.Join(es, ", ") + ")"
	case *ir.RecordLit:
		return w.recordLit(e)
	case *ir.CaseLit:
		return w.caseLit(e)
	case *ir.Lambda:
		return w.lambda(e)
	case *ir.Format:
		var parts []string
		for _, p := range e.Parts {
			if p.TypeOf().Kind == ir.TStr {
				parts = append(parts, paren(w.ctx(p)))
			} else {
				parts = append(parts, rt()+"Text("+bare(w.expr(p))+")")
			}
		}
		switch len(parts) {
		case 0:
			return `""`
		case 1:
			if e.Parts[0].TypeOf().Kind == ir.TStr {
				return parts[0]
			}
			return parts[0]
		}
		return "(" + strings.Join(parts, " + ") + ")"
	case *ir.Check:
		x := w.expr1(e.X, ctx)
		if w.mg.g.cfg.NoContracts {
			return x
		}
		if isIntLit(e.X) {
			x = "int64(" + bare(x) + ")"
		}
		return rt() + "Check(" + bare(x) + ", " + w.mg.desc(e.Want) + ", " + quote(w.mg.at(e.Src)) + ")"
	case *ir.Spawn:
		if len(e.Args) > 4 {
			fail("spawn with more than 4 arguments is not supported by the Go target")
		}
		parts := []string{bare(w.expr(e.Fn))}
		for _, a := range e.Args {
			parts = append(parts, bare(w.expr(a)))
		}
		return rt() + "Spawn" + strconv.Itoa(len(e.Args)) + "(" + strings.Join(parts, ", ") + ")"
	}
	fail("unknown expression %T", e)
	return ""
}

func (w *writer) lit(e *ir.Lit, ctx bool) string {
	rt := w.mg.rt
	switch e.T.Kind {
	case ir.TInt:
		if ctx {
			return e.Value
		}
		return "int64(" + e.Value + ")"
	case ir.TBig:
		return rt() + "BigLit(" + quote(e.Value) + ")"
	case ir.TFloat:
		switch e.Value {
		case "NaN":
			w.mg.use("math")
			return "math.NaN()"
		case "Inf":
			w.mg.use("math")
			return "math.Inf(1)"
		case "-Inf":
			w.mg.use("math")
			return "math.Inf(-1)"
		case "-0.0":
			w.mg.use("math")
			return "math.Copysign(0, -1)"
		}
		if strings.HasPrefix(e.Value, "-") {
			return "(" + e.Value + ")"
		}
		return e.Value
	case ir.TDec:
		return rt() + "DecLit(" + quote(e.Value) + ")"
	case ir.TStr:
		return quote(e.Value)
	case ir.TBool:
		return e.Value
	case ir.TUnit:
		return rt() + "Unit{}"
	}
	fail("literal of type kind %d", e.T.Kind)
	return ""
}

// funcRef names a module function; t (the instantiated function type) adds type arguments to a
// generic function used as a value.
func (w *writer) funcRef(module, name string, t *ir.Type) string {
	if module == "" {
		module = w.mg.m.Name
	}
	n := w.mg.g.names[module]
	if n == nil {
		fail("unknown module %s", module)
	}
	q := ""
	if module != w.mg.m.Name {
		w.mg.use(w.mg.g.modPath + "/" + n.pkg)
		q = n.pkg + "."
	}
	s := q + n.fn[name]
	if t != nil {
		f := w.mg.g.funcs[module+"."+name]
		if f != nil && len(f.TParams) > 0 && t.Kind == ir.TFn {
			s += w.typeArgs(f, t.Args, t.Ret)
		}
	}
	return s
}

// typeArgs gives the explicit type arguments of a generic call, found by matching the callee's
// signature against the instantiated argument and result types.
func (w *writer) typeArgs(f *ir.Func, args []*ir.Type, ret *ir.Type) string {
	m := map[string]*ir.Type{}
	for i, p := range f.Params {
		if i < len(args) {
			unify(p.Type, args[i], m)
		}
	}
	unify(f.Ret, ret, m)
	var out []string
	for _, tp := range f.TParams {
		if t, ok := m[tp]; ok {
			out = append(out, w.mg.goType(t))
		} else {
			out = append(out, w.mg.rt()+"Unit")
		}
	}
	return "[" + strings.Join(out, ", ") + "]"
}

func unify(pat, act *ir.Type, m map[string]*ir.Type) {
	if pat == nil || act == nil || act.Kind == ir.TNever {
		return
	}
	if pat.Kind == ir.TParam {
		if _, ok := m[pat.Name]; !ok {
			c := *act
			c.Refine = nil
			m[pat.Name] = &c
		}
		return
	}
	if pat.Kind != act.Kind {
		return
	}
	for i := range pat.Args {
		if i < len(act.Args) {
			unify(pat.Args[i], act.Args[i], m)
		}
	}
	unify(pat.Ret, act.Ret, m)
}

func (w *writer) unary(e *ir.Unary) string {
	rt := w.mg.rt
	x := w.expr(e.X)
	if e.Op == "not" {
		return "!" + paren(x)
	}
	switch e.T.Kind {
	case ir.TInt:
		return rt() + "NegInt(" + bare(x) + ")"
	case ir.TBig:
		return rt() + "BigNeg(" + bare(x) + ")"
	case ir.TDec:
		return rt() + "DecNeg(" + bare(x) + ")"
	case ir.TFloat:
		if _, ok := e.X.(*ir.Lit); ok {
			return rt() + "FloatNeg(" + bare(x) + ")"
		}
		return "-" + paren(x)
	}
	fail("negation of type kind %d", e.T.Kind)
	return ""
}

var arithName = map[string]string{"add": "Add", "sub": "Sub", "mul": "Mul", "div": "Div", "rem": "Rem"}
var arithOp = map[string]string{"add": "+", "sub": "-", "mul": "*", "div": "/", "rem": "%"}
var cmpOp = map[string]string{"eq": "==", "ne": "!=", "lt": "<", "le": "<=", "gt": ">", "ge": ">="}

func (w *writer) binary(e *ir.Binary) string {
	rt := w.mg.rt
	switch e.Op {
	case "and", "or":
		op := "&&"
		if e.Op == "or" {
			op = "||"
		}
		return "(" + w.expr(e.X) + " " + op + " " + w.expr(e.Y) + ")"
	case "in":
		x, y := bare(w.expr(e.X)), bare(w.expr(e.Y))
		switch e.Operand.Kind {
		case ir.TList:
			return rt() + "ListIn(" + x + ", " + y + ")"
		case ir.TMap:
			return rt() + "MapIn(" + x + ", " + y + ")"
		}
		return rt() + "StrIn(" + x + ", " + y + ")"
	}
	if op, ok := cmpOp[e.Op]; ok {
		k := e.Operand.Kind
		_, xl := e.X.(*ir.Lit)
		_, yl := e.Y.(*ir.Lit)
		native := k == ir.TInt || k == ir.TFloat || k == ir.TStr || (k == ir.TBool && (e.Op == "eq" || e.Op == "ne"))
		if native {
			x, y := w.expr1(e.X, yl == false), w.expr1(e.Y, xl == false)
			if xl && yl && k == ir.TInt {
				x, y = w.expr(e.X), w.expr(e.Y)
			}
			return "(" + paren(x) + " " + op + " " + paren(y) + ")"
		}
		x, y := bare(w.expr(e.X)), bare(w.expr(e.Y))
		switch e.Op {
		case "eq":
			return rt() + "Eq(" + x + ", " + y + ")"
		case "ne":
			return "!" + rt() + "Eq(" + x + ", " + y + ")"
		}
		return "(" + rt() + "Cmp(" + x + ", " + y + ") " + op + " 0)"
	}
	name, ok := arithName[e.Op]
	if !ok {
		fail("unknown operator %s", e.Op)
	}
	switch e.Operand.Kind {
	case ir.TInt:
		return rt() + name + "Int(" + w.ctx(e.X) + ", " + w.ctx(e.Y) + ")"
	case ir.TBig:
		return rt() + "Big" + name + "(" + bare(w.expr(e.X)) + ", " + bare(w.expr(e.Y)) + ")"
	case ir.TDec:
		return rt() + "Dec" + name + "(" + bare(w.expr(e.X)) + ", " + bare(w.expr(e.Y)) + ")"
	case ir.TFloat:
		_, xl := e.X.(*ir.Lit)
		_, yl := e.Y.(*ir.Lit)
		if (xl && yl) || e.Op == "div" || e.Op == "rem" {
			return rt() + "Float" + name + "(" + w.ctx(e.X) + ", " + w.ctx(e.Y) + ")"
		}
		return "(" + paren(w.expr(e.X)) + " " + arithOp[e.Op] + " " + paren(w.expr(e.Y)) + ")"
	case ir.TStr:
		return "(" + paren(w.expr(e.X)) + " + " + paren(w.expr(e.Y)) + ")"
	case ir.TList:
		return rt() + "Concat(" + bare(w.expr(e.X)) + ", " + bare(w.expr(e.Y)) + ")"
	}
	fail("operator %s on type kind %d", e.Op, e.Operand.Kind)
	return ""
}

func (w *writer) getField(e *ir.GetField) string {
	x := paren(w.expr(e.X))
	t := e.X.TypeOf()
	if t.Kind != ir.TNamed {
		fail("field %s of a non-record type", e.Name)
	}
	if t.Module == "" {
		switch t.Name + "." + e.Name {
		case "Opt.value", "Result.value":
			return x + ".Value"
		case "Result.error":
			return x + ".Error"
		case "Entry.key":
			return x + ".Key"
		case "Entry.value":
			return x + ".Value"
		case "Request.method":
			return x + ".Method"
		case "Request.body", "Response.body":
			return x + ".Body"
		case "Response.status":
			return x + ".Status"
		case "Fake.effect":
			return x + ".Effect"
		}
		fail("unknown field %s of %s", e.Name, t.Name)
	}
	if !t.Enum {
		return x + "." + w.mg.fieldName(t, "", e.Name)
	}
	// a field every case has: switch on the case
	def := w.mg.typeDefOf(t)
	ft := w.mg.goType(e.T)
	var b strings.Builder
	b.WriteString("func() " + ft + " {\n\tswitch c := " + bare(w.expr(e.X)) + ".(type) {\n")
	for _, c := range def.Cases {
		b.WriteString("\tcase " + w.mg.namedType(t, c.Name) + ":\n\t\treturn c." + w.mg.fieldName(t, c.Name, e.Name) + "\n")
	}
	b.WriteString("\t}\n\tpanic(\"beak: unreachable\")\n}()")
	return b.String()
}

func (w *writer) recordLit(e *ir.RecordLit) string {
	t := e.T
	var fs []string
	if t.Module == "" {
		names := map[string]string{"key": "Key", "value": "Value", "method": "Method", "body": "Body", "status": "Status", "effect": "Effect"}
		for i, n := range e.Names {
			fs = append(fs, names[n]+": "+w.ctx(e.Fields[i]))
		}
		return w.mg.goType(t) + "{" + strings.Join(fs, ", ") + "}"
	}
	for i, n := range e.Names {
		fs = append(fs, w.mg.fieldName(t, "", n)+": "+w.ctx(e.Fields[i]))
	}
	return w.mg.goType(t) + "{" + strings.Join(fs, ", ") + "}"
}

func (w *writer) caseLit(e *ir.CaseLit) string {
	t := e.T
	rt := w.mg.rt
	if t.Module == "" {
		switch t.Name + "." + e.Case {
		case "Opt.Some":
			return rt() + "Some[" + w.mg.goType(t.Args[0]) + "](" + w.ctx(e.Args[0]) + ")"
		case "Opt.None":
			return rt() + "None[" + w.mg.goType(t.Args[0]) + "]()"
		case "Result.Ok":
			return rt() + "Ok[" + w.mg.goType(t.Args[0]) + ", " + w.mg.goType(t.Args[1]) + "](" + w.ctx(e.Args[0]) + ")"
		case "Result.Err":
			return rt() + "Err[" + w.mg.goType(t.Args[0]) + ", " + w.mg.goType(t.Args[1]) + "](" + w.ctx(e.Args[0]) + ")"
		}
		fail("unknown prelude case %s.%s", t.Name, e.Case)
	}
	def := w.mg.typeDefOf(t)
	c := caseDef(def, e.Case)
	var fs []string
	for i, f := range c.Fields {
		if i < len(e.Args) {
			fs = append(fs, w.mg.fieldName(t, e.Case, f.Name)+": "+w.ctx(e.Args[i]))
		}
	}
	return w.mg.goType(t) + "(" + w.mg.namedType(t, e.Case) + "{" + strings.Join(fs, ", ") + "})"
}

func (w *writer) lambda(e *ir.Lambda) string {
	var ps []string
	for _, p := range e.Params {
		ps = append(ps, local(p.Name)+" "+w.mg.goType(p.Type))
	}
	ret := e.T.Ret
	sub := &writer{mg: w.mg, used: w.used, temps: w.temps, alias: w.alias, ind: 1, ret: append(append([]*ir.Type{}, w.ret...), ret)}
	sub.stmts(e.Body)
	sub.end(e.Body)
	return "func(" + strings.Join(ps, ", ") + ") " + w.mg.goType(ret) + " {\n" + sub.b.String() + "}"
}

// preludeRef wraps a prelude operation used as a function value in a function literal.
func (w *writer) preludeRef(e *ir.PreludeRef) string {
	t := e.T
	var ps []string
	var args []ir.Expr
	for i, a := range t.Args {
		n := "a" + strconv.Itoa(i)
		ps = append(ps, n+" "+w.mg.goType(a))
		args = append(args, &ir.Local{T: a, Name: n})
	}
	body := w.prim(&ir.Prim{T: t.Ret, Op: e.Op, Args: args})
	return "func(" + strings.Join(ps, ", ") + ") " + w.mg.goType(t.Ret) + " { return " + bare(body) + " }"
}

// primName gives the runtime function of a prelude operation: the parts of its name split at
// '.' and '_', each capitalized (len.str -> LenStr, sort_by -> SortBy).
func primName(op string) string {
	var b strings.Builder
	for _, part := range strings.FieldsFunc(op, func(r rune) bool { return r == '.' || r == '_' }) {
		b.WriteString(strings.ToUpper(part[:1]) + part[1:])
	}
	return b.String()
}

func (w *writer) prim(e *ir.Prim) string {
	rt := w.mg.rt
	switch e.Op {
	case "len.list":
		return "int64(len(" + bare(w.expr(e.Args[0])) + "))"
	case "len.map":
		return "int64(" + paren(w.expr(e.Args[0])) + ".Len())"
	case "chan":
		return rt() + "NewChan[" + w.mg.goType(e.T.Args[0]) + "](" + w.args(e.Args, true) + ")"
	case "json.decode":
		return rt() + "JsonDecode[" + w.mg.goType(e.TypeArg) + "](" + w.args(e.Args, true) + ", " + w.mg.desc(e.TypeArg) + ")"
	case "db.get":
		return rt() + "DbGet[" + w.mg.goType(e.T.Args[0].Args[0]) + "](" + w.args(e.Args, true) + ")"
	}
	// fixed parameter types: untyped constants are fine
	ctx := false
	switch e.Op {
	case "range", "random.int", "pow.int", "pow.big", "pow.float", "pow.dec", "div", "at.str", "slice.str", "fixed_clock", "seeded",
		"abs.int", "int.int", "float.int", "dec.int", "big.int", "http.reply":
		ctx = true
	}
	var args []string
	for i, a := range e.Args {
		c := ctx
		if e.Op == "http.reply" && i == 1 {
			c = false
		}
		args = append(args, bare(w.expr1(a, c)))
	}
	return rt() + primName(e.Op) + "(" + strings.Join(args, ", ") + ")"
}
