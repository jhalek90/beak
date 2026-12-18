package types

import (
	"fmt"
	"strings"

	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/diag"
)

// bodies checks the functions, examples and specs of a module.
func (p *Program) bodies(m *module) {
	if m.checked {
		return
	}
	m.checked = true
	for _, d := range m.file.AST.Decls {
		r := &reporter{m: m}
		r.push(d)
		c := &fnCtx{p: p, m: m, r: r, info: m.info, owner: d}
		c.open()
		start := len(m.info.Diags.Items)
		switch d := d.(type) {
		case *ast.FnDecl:
			c.fn(d)
			c.finish()
			// effects and contracts only for a definition without type errors (cascade)
			ok := true
			for _, dg := range m.info.Diags.Items[start:] {
				if !dg.IsWarning() && diag.Phase(dg.Code) == 0 {
					ok = false
				}
			}
			if sigs := m.fns[d.Name]; len(sigs) > 0 && sigs[0].Node == d {
				c.checkEffects(d, sigs[0], ok)
				if ok {
					c.checkContracts(d)
				}
			}
			continue
		case *ast.ExampleDecl:
			c.inTest = true
			c.lines(d.Lines)
		case *ast.SpecDecl:
			c.inTest = true
			for _, pr := range d.Forall {
				t := p.resolveType(r, m, pr.Type, nil)
				if b := noGenerator(t); b != nil {
					r.report("E219", pr, "", typeString(b, m.name), nil, "no generator for %s: a spec cannot draw Fn, Chan or Task values", typeString(t, m.name))
				}
				// a generator draws values of t that satisfy its refinements (spec.md 10.5)
				m.info.Generators = append(m.info.Generators, Generator{Spec: d, Param: pr, Type: t})
				c.bind(pr.Name, t, "forall", false, pr)
			}
			c.lines(d.Lines)
		}
		c.finish()
	}
}

func noGenerator(t *Type) *Type {
	t = resolve(t)
	switch t.Kind {
	case KFn, KChan, KTask:
		return t
	}
	for _, a := range t.Args {
		if b := noGenerator(a); b != nil {
			return b
		}
	}
	return nil
}

func (c *fnCtx) fn(d *ast.FnDecl) {
	sigs := c.m.fns[d.Name]
	if len(sigs) == 0 || sigs[0].Node != d {
		return
	}
	sig := sigs[0]
	for i, pr := range d.Params {
		if i < len(sig.Params) {
			c.bind(pr.Name, sig.Params[i], "param", false, pr)
		}
	}
	c.ret = sig.Ret
	for _, ct := range d.Req {
		c.r.push(ct)
		c.contract(ct)
		c.r.pop()
	}
	rt := resolve(sig.Ret)
	c.result = sig.Ret
	if rt.Kind == KNamed && rt.Decl.Module == "" && (rt.Decl.Name == "Opt" || rt.Decl.Name == "Result") {
		c.result = rt.Args[0]
	}
	for _, ct := range d.Ens {
		c.r.push(ct)
		c.contract(ct)
		c.r.pop()
	}
	c.result = nil
	if d.Body == nil {
		return
	}
	if rt.Kind == KUnit {
		c.block(d.Body, nil, false)
		return
	}
	t := c.block(d.Body, sig.Ret, true)
	if k := resolve(t).Kind; k == KUnit && len(d.Body.Stmts) > 0 {
		last := d.Body.Stmts[len(d.Body.Stmts)-1]
		if !producesValue(last) {
			c.r.push(last)
			c.r.report("E202", last, typeString(sig.Ret, c.m.name), "Unit", nil,
				"%s must end with a value of type %s (or return one)", d.Name, typeString(sig.Ret, c.m.name))
			c.r.pop()
		}
	}
}

// producesValue reports whether a statement can be a body's value.
func producesValue(s ast.Stmt) bool {
	switch s := s.(type) {
	case *ast.ExprStmt, *ast.Return, *ast.Select:
		return true
	case *ast.Block:
		return len(s.Stmts) > 0 && producesValue(s.Stmts[len(s.Stmts)-1])
	}
	return false
}

func (c *fnCtx) contract(ct *ast.Contract) {
	c.inContract = true
	t := c.infer(ct.Cond, tBool)
	c.inContract = false
	if !c.p.u.unify(t, tBool) && !isErr(t) {
		c.r.report("E402", ct.Cond, "Bool", t.String(), nil, "a contract must be a Bool expression, got %s", t.String())
		return
	}
	c.contracts = append(c.contracts, ct)
}

// finish reports unresolved binding types (E208) and unused lets (W221).
func (c *fnCtx) finish() {
	reported := false
	for _, l := range c.locals {
		if !reported && (l.kind == "let" || l.kind == "var" || l.kind == "given") && hasVar(l.typ) {
			c.r.stack = []ast.Node{l.node}
			c.r.report("E208", l.node, "let "+l.name+":<type>=...", typeString(deep(l.typ), c.m.name), nil,
				"the type of %s cannot be inferred (%s); give it with a typed %s", l.name, typeString(deep(l.typ), c.m.name), l.kind)
			reported = true
		}
		if !l.used && (l.kind == "let" || l.kind == "var") && !strings.HasPrefix(l.name, "_") {
			c.r.stack = []ast.Node{l.node}
			c.r.report("W221", l.node, "", l.name, nil, "%s %s is never used (name it _ to discard on purpose)", l.kind, l.name)
		}
	}
	for i, b := range c.info.binds[c.owner] {
		c.info.binds[c.owner][i].typ = deep(b.typ)
	}
}

func (c *fnCtx) lines(ss []ast.Stmt) {
	for _, s := range ss {
		c.r.push(s)
		switch s := s.(type) {
		case *ast.Given:
			c.given(s)
		case *ast.Expect:
			c.expect(s.Cond, tBool)
		default:
			c.stmt(s)
		}
		c.r.pop()
	}
}

func (c *fnCtx) given(g *ast.Given) {
	if effectModules[g.Name] && g.Type == nil {
		t := c.infer(g.Value, nil)
		if r := resolve(t); !isErr(r) && !(r.Kind == KNamed && r.Decl.Name == "Fake" && r.Decl.Module == "") {
			c.r.report("E202", g.Value, "a fake (memdb, fixed_clock, seeded, mem_fs)", t.String(), nil,
				"given %s installs a fake for the effect %s: its value must be a fake such as memdb(...)", g.Name, g.Name)
		}
		return
	}
	var t *Type
	if g.Type != nil {
		t = c.p.resolveType(c.r, c.m, g.Type, nil)
		c.expect(g.Value, t)
	} else {
		t = c.infer(g.Value, nil)
	}
	c.bind(g.Name, t, "given", false, g)
}

// block checks a block in a new scope. With value set, its last statement gives the block's
// value, checked against want; otherwise every statement is a statement (Unit).
func (c *fnCtx) block(b *ast.Block, want *Type, value bool) *Type {
	c.open()
	defer c.shut()
	t := tUnit
	for i, s := range b.Stmts {
		c.r.push(s)
		if value && i == len(b.Stmts)-1 {
			t = c.valueStmt(s, want)
		} else if c.stmt(s) {
			t = tNever
		}
		c.r.pop()
	}
	return t
}

// valueStmt checks the last statement of a block used as a value.
func (c *fnCtx) valueStmt(s ast.Stmt, want *Type) *Type {
	switch s := s.(type) {
	case *ast.ExprStmt:
		switch x := s.X.(type) {
		case *ast.If:
			if !x.Inline {
				return c.record(x, c.ifExpr(x, want, true))
			}
		case *ast.Match:
			return c.record(x, c.matchExpr(x, want, true))
		}
		return c.expect(s.X, want)
	case *ast.Select:
		return c.selectStmt(s, want, true)
	}
	if c.stmt(s) {
		return tNever
	}
	return tUnit
}

// stmt checks a statement; it reports whether the statement never completes (return, break,
// continue).
func (c *fnCtx) stmt(s ast.Stmt) bool {
	switch s := s.(type) {
	case *ast.Let:
		var t *Type
		if s.Type != nil {
			t = c.p.resolveType(c.r, c.m, s.Type, nil)
			c.expect(s.Value, t)
		} else {
			t = c.infer(s.Value, nil)
			if s.Name != "_" && resolve(t).Kind == KNever {
				t = tUnit
			}
		}
		c.bind(s.Name, t, "let", false, s)
	case *ast.Var:
		var t *Type
		if s.Type != nil {
			t = c.p.resolveType(c.r, c.m, s.Type, nil)
			c.expect(s.Value, t)
		} else {
			t = strip(c.infer(s.Value, nil))
		}
		c.bind(s.Name, t, "var", true, s)
	case *ast.Assign:
		l := c.lookup(s.Name)
		if l == nil {
			c.infer(s.Value, nil)
			id := &ast.Ident{Name: s.Name}
			id.Sp = s.Sp
			c.unknownName(id, s.Name)
			return false
		}
		if !l.mutable {
			var fix []diag.FixOp
			if l.kind == "let" {
				if ls, ok := l.node.(*ast.Let); ok {
					c.r.push(ls)
					fix = c.r.fixReplace(ls, "var"+strings.TrimPrefix(c.r.src(ls), "let"))
					c.r.pop()
				}
			}
			kind := l.kind
			if kind == "param" {
				kind = "parameter"
			} else if kind == "for" || kind == "forall" || kind == "arm" || kind == "select" || kind == "lambda" {
				kind = "binder"
			}
			c.r.report("E217", s, "a var", kind+" "+s.Name, fix, "%s is a %s and cannot be assigned; declare it with var", s.Name, kind)
		}
		c.expect(s.Value, l.typ)
	case *ast.ExprStmt:
		switch x := s.X.(type) {
		case *ast.If:
			if !x.Inline {
				c.record(x, c.ifExpr(x, nil, false))
				return false
			}
		case *ast.Match:
			if !x.Inline {
				c.record(x, c.matchExpr(x, nil, false))
				return false
			}
		}
		t := c.infer(s.X, nil)
		r := resolve(t)
		switch r.Kind {
		case KUnit, KErr, KNever:
		case KVar:
			c.p.u.unify(t, tUnit)
		default:
			c.r.report("E210", s.X, "Unit", r.String(), c.r.fixReplace(s.X, "let _="+c.r.src(s.X)),
				"unused value of type %s: use it, or discard it with let _=", r.String())
		}
	case *ast.For:
		it := resolve(c.infer(s.Iter, nil))
		var ts []*Type
		switch it.Kind {
		case KList, KChan:
			if it.Kind == KChan {
				c.useEff(s, []string{"task"}, "for over a channel")
			}
			ts = []*Type{it.Args[0]}
		case KMap:
			ts = []*Type{it.Args[0], it.Args[1]}
		case KErr:
		case KVar:
			c.r.report("E208", s.Iter, "a typed let", "", nil, "the type of this collection is not known yet; give it with a typed let")
		default:
			c.r.report("E202", s.Iter, "List, Map or Chan", it.String(), nil, "for needs a List, a Map or a Chan, got %s", it.String())
		}
		if ts != nil && len(ts) != len(s.Names) {
			what := "for x in xs"
			if it.Kind == KMap {
				what = "for k,v in m"
			}
			c.r.report("E209", s, what, strings.Join(s.Names, ","), nil, "a %s takes %d binder(s): %s", strings.Split(it.String(), "<")[0], len(ts), what)
			ts = nil
		}
		c.open()
		for i, n := range s.Names {
			t := tErr
			if ts != nil {
				t = ts[i]
			}
			c.bind(n, t, "for", false, s)
		}
		c.loops++
		c.block(s.Body, nil, false)
		c.loops--
		c.shut()
	case *ast.While:
		c.expect(s.Cond, tBool)
		c.loops++
		c.block(s.Body, nil, false)
		c.loops--
	case *ast.Select:
		c.selectStmt(s, nil, false)
	case *ast.Return:
		if c.ret == nil {
			c.r.report("E202", s, "", "return", nil, "return is only allowed in a function")
			return true
		}
		if s.Value == nil {
			if k := resolve(c.ret).Kind; k != KUnit && k != KErr {
				c.r.report("E202", s, typeString(c.ret, c.m.name), "Unit", nil, "return needs a value of type %s", typeString(c.ret, c.m.name))
			}
			return true
		}
		c.expect(s.Value, c.ret)
		return true
	case *ast.Break, *ast.Continue:
		if c.loops == 0 {
			w := "break"
			if _, ok := s.(*ast.Continue); ok {
				w = "continue"
			}
			c.r.report("E221", s, "", w, nil, "%s outside a loop", w)
		}
		return true
	case *ast.Block:
		c.block(s, nil, false)
	case *ast.Given:
		c.r.report("E202", s, "", "given", nil, "given is only allowed in an example or spec")
	case *ast.Expect:
		c.r.report("E202", s, "", "expect", nil, "expect is only allowed in an example or spec")
	}
	return false
}

// ifExpr checks an if. As a value every branch gives a value of one type and else is required;
// as a statement the branches are statement blocks.
func (c *fnCtx) ifExpr(x *ast.If, want *Type, value bool) *Type {
	if x.Inline {
		c.expect(x.Cond, tBool)
		if want != nil {
			c.expect(x.ThenX, want)
			c.expect(x.ElseX, want)
			return want
		}
		tt := c.infer(x.ThenX, nil)
		et := c.infer(x.ElseX, strip(tt))
		if !c.p.u.unify(tt, et) {
			c.mismatch(x.ElseX, et, strip(tt), "both branches of if must have the same type")
			return tErr
		}
		if resolve(tt).Kind == KNever {
			return strip(et)
		}
		return strip(tt)
	}
	var res *Type = want
	for _, br := range x.Branches {
		c.r.push(br)
		c.expect(br.Cond, tBool)
		res = c.branch(br.Body, res, value)
		c.r.pop()
	}
	if x.Else != nil {
		res = c.branch(x.Else, res, value)
	} else if value {
		c.r.report("E202", x, "an else block", "", nil, "an if used as a value needs an else block")
		return tErr
	}
	if !value {
		return tUnit
	}
	if res == nil {
		return tNever
	}
	return res
}

// branch checks one branch block; as a value it unifies the block's value with the result so far.
func (c *fnCtx) branch(b *ast.Block, res *Type, value bool) *Type {
	if !value {
		c.block(b, nil, false)
		return nil
	}
	if res != nil {
		c.block(b, res, true)
		return res
	}
	t := c.block(b, nil, true)
	if resolve(t).Kind == KNever {
		return nil
	}
	return strip(t)
}

func (c *fnCtx) selectStmt(s *ast.Select, want *Type, value bool) *Type {
	c.useEff(s, []string{"task"}, "select")
	res := want
	for _, a := range s.Arms {
		c.r.push(a)
		c.open()
		if !a.Else {
			ct := resolve(c.infer(a.Chan, nil))
			var bt *Type = tErr
			switch ct.Kind {
			case KChan:
				bt = named(c.p.prelude.types["Opt"], ct.Args[0])
			case KErr:
			default:
				c.r.report("E202", a.Chan, "Chan<T>", ct.String(), nil, "recv needs a channel, got %s", ct.String())
			}
			c.bind(a.Name, bt, "select", false, a)
		}
		if a.Body != nil {
			res = c.branch(a.Body, res, value)
		} else if value {
			if res != nil {
				c.expect(a.Value, res)
			} else if t := c.infer(a.Value, nil); resolve(t).Kind != KNever {
				res = strip(t)
			}
		} else {
			t := c.infer(a.Value, nil)
			if k := resolve(t).Kind; k != KUnit && k != KErr && k != KNever && k != KVar {
				c.r.report("E210", a.Value, "Unit", t.String(), nil, "unused value of type %s in a select arm", t.String())
			}
		}
		c.shut()
		c.r.pop()
	}
	if !value {
		return tUnit
	}
	if res == nil {
		return tNever
	}
	return res
}

// matchExpr checks a match: subjects, patterns, guards, arm values, exhaustiveness (E211) and
// unreachable arms (W222).
func (c *fnCtx) matchExpr(x *ast.Match, want *Type, value bool) *Type {
	var sts []*Type
	for _, s := range x.Subjects {
		sts = append(sts, strip(c.infer(s, nil)))
	}
	res := want
	var rows []*armRow
	for _, a := range x.Arms {
		c.r.push(a)
		c.open()
		row := &armRow{arm: a, guard: a.Guard != nil}
		if len(a.Patterns) != len(sts) {
			c.r.report("E209", a, fmt.Sprintf("%d pattern(s)", len(sts)), fmt.Sprint(len(a.Patterns)), nil,
				"this match has %d subject(s), but the arm has %d pattern(s)", len(sts), len(a.Patterns))
			row = nil
		} else {
			for i, p := range a.Patterns {
				ap := c.pattern(p, sts[i])
				if ap == nil {
					row = nil
				} else if row != nil {
					row.pats = append(row.pats, ap)
				}
			}
		}
		if a.Guard != nil {
			c.expect(a.Guard, tBool)
		}
		switch {
		case a.Body != nil:
			res = c.branch(a.Body, res, value)
		case !value:
			t := c.infer(a.Value, nil)
			if k := resolve(t).Kind; k != KUnit && k != KErr && k != KNever && k != KVar {
				c.r.report("E210", a.Value, "Unit", t.String(), c.r.fixReplace(a.Value, "let _="+c.r.src(a.Value)),
					"unused value of type %s in a match arm", t.String())
			}
		case res != nil:
			c.expect(a.Value, res)
		default:
			if t := c.infer(a.Value, nil); resolve(t).Kind != KNever {
				res = strip(t)
			}
		}
		c.shut()
		c.r.pop()
		if row != nil {
			rows = append(rows, row)
		} else {
			rows = append(rows, &armRow{arm: a, broken: true})
		}
	}
	c.exhaustive(x, sts, rows, res)
	if !value || res == nil {
		if value {
			return tNever
		}
		return tUnit
	}
	return res
}
