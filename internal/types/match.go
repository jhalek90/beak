package types

import (
	"fmt"
	"strings"

	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/diag"
)

// Exhaustiveness and reachability follow the usefulness algorithm of Maranget ("Warnings for
// pattern matching", 2007): a row of patterns is useful against a matrix of earlier rows when
// some value matches it and no earlier row. A match is exhaustive when the all-wildcard row is
// not useful against its unguarded arms; an arm is unreachable when it is not useful against the
// unguarded arms above it. Enums and Bool have finite constructor sets; numbers and strings
// (literal patterns) never do, so they need a _ or binder arm.

// pat is a pattern in the abstract form the algorithm uses.
type pat struct {
	wild bool
	name string // case name, "true", "false", or "lit:<value>" for a literal
	args []*pat
	ci   *CaseInfo
}

type armRow struct {
	arm    *ast.Arm
	pats   []*pat
	guard  bool
	broken bool // a pattern had an error; skip the analysis
}

type ctor struct {
	name string
	args []*Type
	ci   *CaseInfo
}

var wildPat = &pat{wild: true}

// pattern checks a pattern against the subject type t, binds its names, and gives its abstract
// form (nil after an error).
func (c *fnCtx) pattern(p ast.Pattern, t *Type) *pat {
	switch p := p.(type) {
	case *ast.WildPat:
		return wildPat
	case *ast.BindPat:
		c.bind(p.Name, t, "arm", false, p)
		return wildPat
	case *ast.LitPat:
		lt := c.infer(p.Lit, nil)
		if !c.p.u.unify(lt, t) {
			c.mismatch(p.Lit, lt, t, "this pattern does not fit the subject")
			return nil
		}
		if bl, ok := p.Lit.(*ast.BasicLit); ok && bl.Kind == ast.LitBool {
			return &pat{name: bl.Raw}
		}
		key := c.r.src(p.Lit)
		if cv := c.constOf(p.Lit); cv != nil {
			if cv.num != nil {
				if p.Neg {
					key = "-" + cv.num.RatString()
				} else {
					key = cv.num.RatString()
				}
			} else if cv.str != nil {
				key = fmt.Sprintf("%q", *cv.str)
			}
		}
		return &pat{name: "lit:" + key}
	case *ast.CasePat:
		rt := resolve(t)
		ci := c.resolveCase(p, nil, p.Enum, p.Name, rt)
		if ci == nil {
			for _, a := range p.Args {
				c.pattern(a, tErr)
			}
			return nil
		}
		if rt.Kind == KErr {
			for _, a := range p.Args {
				c.pattern(a, tErr)
			}
			return nil
		}
		if rt.Kind == KVar {
			c.p.u.unify(rt, c.enumType(ci.Enum, nil))
			rt = resolve(rt)
		}
		if rt.Kind != KNamed || rt.Decl != ci.Enum {
			c.r.report("E202", p, rt.String(), ci.Enum.Name, nil, "%s is a case of %s, but the subject is %s", p.Name, ci.Enum.Name, rt.String())
			for _, a := range p.Args {
				c.pattern(a, tErr)
			}
			return nil
		}
		if len(p.Args) != len(ci.Fields) {
			c.r.report("E209", p, c.caseShape(ci), fmt.Sprintf("%d pattern(s)", len(p.Args)), nil,
				"%s has %d payload value(s), the pattern gives %d", ci.Name, len(ci.Fields), len(p.Args))
			for _, a := range p.Args {
				c.pattern(a, tErr)
			}
			return nil
		}
		args := declArgs(rt)
		out := &pat{name: ci.Name, ci: ci}
		ok := true
		for i, a := range p.Args {
			ap := c.pattern(a, subst(ci.Fields[i].Type, args))
			if ap == nil {
				ok = false
			}
			out.args = append(out.args, ap)
		}
		if !ok {
			return nil
		}
		return out
	}
	return nil
}

// ctors gives the constructors of a type with a finite set, or nil.
func (c *fnCtx) ctors(t *Type) []ctor {
	t = resolve(t)
	switch t.Kind {
	case KBool:
		return []ctor{{name: "false"}, {name: "true"}}
	case KNamed:
		if !t.Decl.Enum {
			return nil
		}
		args := declArgs(t)
		var out []ctor
		for _, ci := range t.Decl.Cases {
			k := ctor{name: ci.Name, ci: ci}
			for _, f := range ci.Fields {
				k.args = append(k.args, subst(f.Type, args))
			}
			out = append(out, k)
		}
		return out
	}
	return nil
}

func (c *fnCtx) argTypes(t *Type, h *pat) []*Type {
	if strings.HasPrefix(h.name, "lit:") {
		return nil
	}
	for _, k := range c.ctors(t) {
		if k.name == h.name {
			return k.args
		}
	}
	out := make([]*Type, len(h.args))
	for i := range out {
		out[i] = tErr
	}
	return out
}

func wilds(n int) []*pat {
	out := make([]*pat, n)
	for i := range out {
		out[i] = wildPat
	}
	return out
}

func cat(a []*pat, b []*pat) []*pat     { return append(append([]*pat{}, a...), b...) }
func catT(a []*Type, b []*Type) []*Type { return append(append([]*Type{}, a...), b...) }

func specialize(rows [][]*pat, name string, arity int) [][]*pat {
	var out [][]*pat
	for _, r := range rows {
		h := r[0]
		switch {
		case h.wild:
			out = append(out, cat(wilds(arity), r[1:]))
		case h.name == name:
			out = append(out, cat(h.args, r[1:]))
		}
	}
	return out
}

func defaultRows(rows [][]*pat) [][]*pat {
	var out [][]*pat
	for _, r := range rows {
		if r[0].wild {
			out = append(out, r[1:])
		}
	}
	return out
}

func complete(rows [][]*pat, cs []ctor) bool {
	used := map[string]bool{}
	for _, r := range rows {
		if !r[0].wild {
			used[r[0].name] = true
		}
	}
	for _, k := range cs {
		if !used[k.name] {
			return false
		}
	}
	return true
}

func (c *fnCtx) useful(rows [][]*pat, q []*pat, tys []*Type) bool {
	if len(q) == 0 {
		return len(rows) == 0
	}
	h := q[0]
	if !h.wild {
		return c.useful(specialize(rows, h.name, len(h.args)), cat(h.args, q[1:]), catT(c.argTypes(tys[0], h), tys[1:]))
	}
	cs := c.ctors(tys[0])
	if cs != nil && complete(rows, cs) {
		for _, k := range cs {
			if c.useful(specialize(rows, k.name, len(k.args)), cat(wilds(len(k.args)), q[1:]), catT(k.args, tys[1:])) {
				return true
			}
		}
		return false
	}
	return c.useful(defaultRows(rows), q[1:], tys[1:])
}

const maxWitnesses = 8

// missing gives example value shapes that no row matches (at most maxWitnesses).
func (c *fnCtx) missing(rows [][]*pat, tys []*Type) [][]*pat {
	if len(tys) == 0 {
		if len(rows) == 0 {
			return [][]*pat{{}}
		}
		return nil
	}
	cs := c.ctors(tys[0])
	var out [][]*pat
	if cs != nil && complete(rows, cs) {
		for _, k := range cs {
			n := len(k.args)
			for _, w := range c.missing(specialize(rows, k.name, n), catT(k.args, tys[1:])) {
				out = append(out, cat([]*pat{{name: k.name, args: w[:n], ci: k.ci}}, w[n:]))
				if len(out) >= maxWitnesses {
					return out
				}
			}
		}
		return out
	}
	ws := c.missing(defaultRows(rows), tys[1:])
	if len(ws) == 0 {
		return nil
	}
	if cs == nil {
		for _, w := range ws {
			out = append(out, cat([]*pat{wildPat}, w))
		}
		return out
	}
	used := map[string]bool{}
	for _, r := range rows {
		if !r[0].wild {
			used[r[0].name] = true
		}
	}
	for _, k := range cs {
		if used[k.name] {
			continue
		}
		for _, w := range ws {
			out = append(out, cat([]*pat{{name: k.name, args: wilds(len(k.args)), ci: k.ci}}, w))
			if len(out) >= maxWitnesses {
				return out
			}
		}
	}
	return out
}

func (c *fnCtx) patText(p *pat) string {
	if p.wild {
		return "_"
	}
	name := strings.TrimPrefix(p.name, "lit:")
	if p.ci != nil && len(c.m.cases[name])+len(c.p.prelude.cases[name]) > 1 {
		name = p.ci.Enum.qualName(c.m.name) + "." + name
	}
	if len(p.args) == 0 {
		return name
	}
	var as []string
	for _, a := range p.args {
		as = append(as, c.patText(a))
	}
	return name + "(" + strings.Join(as, ",") + ")"
}

func (c *fnCtx) rowText(ps []*pat) string {
	var parts []string
	for _, p := range ps {
		parts = append(parts, c.patText(p))
	}
	return strings.Join(parts, ",")
}

// exhaustive reports unreachable arms (W222) and missing cases (E211).
func (c *fnCtx) exhaustive(x *ast.Match, sts []*Type, rows []*armRow, res *Type) {
	for _, t := range sts {
		if isErr(t) {
			return
		}
	}
	var matrix [][]*pat
	for _, r := range rows {
		if r.broken {
			return
		}
	}
	for _, r := range rows {
		if !c.useful(matrix, r.pats, sts) {
			var fix []diag.FixOp
			if !x.Inline && r.arm.ID != "" {
				fix = []diag.FixOp{{Op: "delete", ID: r.arm.ID}}
			}
			c.r.push(r.arm)
			c.r.report("W222", r.arm, "", c.rowText(r.pats), fix, "unreachable arm: the arms above already match %s", c.rowText(r.pats))
			c.r.pop()
		}
		if !r.guard {
			matrix = append(matrix, r.pats)
		}
	}
	miss := c.missing(matrix, sts)
	if len(miss) == 0 {
		return
	}
	var heads []string
	for _, w := range miss {
		heads = append(heads, c.rowText(w))
	}
	var fix []diag.FixOp
	if body := defaultBody(res); body != "" && !x.Inline && len(x.Arms) > 0 {
		if last := x.Arms[len(x.Arms)-1]; last.ID != "" {
			var lines []string
			for _, h := range heads {
				lines = append(lines, h+"->"+body)
			}
			fix = []diag.FixOp{{Op: "insert_after", ID: last.ID, Text: strings.Join(lines, "\n")}}
		}
	}
	note := ""
	for _, r := range rows {
		if r.guard {
			note = " (arms with a guard do not count)"
			break
		}
	}
	c.r.report("E211", x, strings.Join(heads, " | "), "", fix, "match is not exhaustive: no arm for %s%s", strings.Join(heads, ", "), note)
}

// defaultBody gives a body for a generated arm when one is mechanical: () for a Unit match,
// None for Opt, Err("unhandled case") for a Result with a Str error. Otherwise "".
func defaultBody(res *Type) string {
	r := resolve(res)
	if r == nil || r.Kind == KUnit {
		return "()"
	}
	if r.Kind == KNamed && r.Decl.Module == "" {
		switch r.Decl.Name {
		case "Opt":
			return "None"
		case "Result":
			if resolve(r.Args[1]).Kind == KStr {
				return `Err("unhandled case")`
			}
		}
	}
	return ""
}
