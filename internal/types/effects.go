package types

import (
	"sort"
	"strings"

	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/diag"
)

// Effects (spec.md section 8, docs/effects.md). The type checker records every effect use while
// it checks a body (a call of a prelude or user function that has effects, a call of a function
// value, spawn, select, a for over a channel, the function argument of a prelude higher-order
// function); after the body type-checks without errors, checkEffects compares the uses with the
// signature (E301, E304, W305) and the contract uses with purity (E401).

// knownEffects are the v1 effects (D10). A parent covers its children.
var knownEffects = map[string]bool{"fs": true, "fs.read": true, "fs.write": true, "db": true,
	"db.read": true, "db.write": true, "http": true, "clock": true, "random": true, "env": true,
	"log": true, "task": true}

// EffectNames lists the v1 effects in a fixed order, for docs and help.
func EffectNames() []string {
	return []string{"fs", "fs.read", "fs.write", "db", "db.read", "db.write", "http", "clock",
		"random", "env", "log", "task"}
}

// BlockingEffects are the effects that may block (spec.md section 8, D1).
var BlockingEffects = map[string]bool{"task": true, "http": true, "db": true, "db.read": true,
	"db.write": true, "fs": true, "fs.read": true, "fs.write": true}

func effectParent(e string) string {
	if i := strings.IndexByte(e, '.'); i > 0 {
		return e[:i]
	}
	return ""
}

// covers reports whether the declared effect d allows the use u.
func covers(d, u string) bool { return d == u || effectParent(u) == d }

// coveredBy reports whether some effect of set allows u.
func coveredBy(u string, set []string) bool {
	for _, d := range set {
		if covers(d, u) {
			return true
		}
	}
	return false
}

// normEffects gives a set without duplicates and without children of a parent in the set,
// keeping the first-seen order.
func normEffects(es []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, e := range es {
		if seen[e] {
			continue
		}
		seen[e] = true
		out = append(out, e)
	}
	var kept []string
	for _, e := range out {
		if p := effectParent(e); p != "" && seen[p] {
			continue
		}
		kept = append(kept, e)
	}
	return kept
}

// sortedNorm gives normEffects in sorted order.
func sortedNorm(es []string) []string {
	out := normEffects(es)
	sort.Strings(out)
	return out
}

func effText(es []string) string { return "!{" + strings.Join(es, ",") + "}" }

// checkEffectNames reports unknown effect names (E303) with a typo fix. It gives false when one
// is unknown.
func (p *Program) checkEffectNames(r *reporter, list []*ast.Effect) bool {
	ok := true
	for _, e := range list {
		if knownEffects[e.Name] {
			continue
		}
		ok = false
		if r.m == nil || r.m.name == "" {
			continue
		}
		var cands []string
		for k := range knownEffects {
			cands = append(cands, k)
		}
		expected := strings.Join(EffectNames(), " ")
		if c := closest(e.Name, cands); c != "" {
			r.report("E303", e, c, e.Name, r.fixReplaceName(e, e.Name, c), "unknown effect %s (did you mean %s?)", e.Name, c)
		} else {
			r.report("E303", e, expected, e.Name, nil, "unknown effect %s; the effects are %s", e.Name, expected)
		}
	}
	return ok
}

// effUse is one use of an effect in a body.
type effUse struct {
	eff      string
	pos      diag.Pos
	id       string
	what     string // what uses it: "db.get", "spawn", "select"
	spawn    bool   // inside a spawn: E304 instead of E301
	contract bool   // inside a req or ens: E401
}

// useEff records that the expression or statement at uses effects (what names the cause).
func (c *fnCtx) useEff(at ast.Node, effs []string, what string) {
	var known []string
	for _, e := range effs {
		if knownEffects[e] { // an unknown name is E303 where it is written
			known = append(known, e)
		}
	}
	effs = known
	if len(effs) == 0 {
		return
	}
	for _, f := range c.lamEffs {
		for _, e := range effs {
			f[e] = true
		}
	}
	if c.inTest {
		return // examples and specs run on fakes (spec.md 10.4)
	}
	id, _ := c.r.idOf()
	if b := ast.NodeBase(at).ID; b != "" {
		id = b
	}
	for _, e := range effs {
		c.uses = append(c.uses, effUse{eff: e, pos: at.Span().Start, id: id, what: what,
			spawn: c.spawn > 0, contract: c.inContract})
	}
}

// effFlow checks that a function value with effects goes only where its Fn type allows them:
// a lambda passed to a parameter Fn(Int)->Int!{db.read}, a typed let, a return value (E301).
// Prelude higher-order functions take the effects of their argument instead (noEffFlow).
func (c *fnCtx) effFlow(x ast.Expr, got, want *Type) {
	if c.noEffFlow[x] {
		return
	}
	g, w := resolve(got), resolve(want)
	if g == nil || w == nil || g.Kind != KFn || w.Kind != KFn {
		return
	}
	var extra []string
	for _, e := range g.Effects {
		if !coveredBy(e, w.Effects) {
			extra = append(extra, e)
		}
	}
	if len(extra) == 0 {
		return
	}
	allowed := "none"
	if len(w.Effects) > 0 {
		allowed = strings.Join(w.Effects, ",")
	}
	c.r.report("E301", x, typeString(w, c.m.name), typeString(g, c.m.name), nil,
		"this function value has effect %s, but the Fn type it goes to allows %s: add the effect to that Fn type or remove the call",
		strings.Join(extra, ","), allowed)
}

// fnEffects is the effect summary of one function, for beak show --effects.
type fnEffects struct {
	declared []string
	used     []string
	known    bool // the body type-checked, so used is complete
}

// checkEffects compares a function's effect uses with its signature, after its body checked
// without type errors.
func (c *fnCtx) checkEffects(d *ast.FnDecl, sig *FnSig, bodyOK bool) {
	var used []string
	for _, u := range c.uses {
		if !u.contract {
			used = append(used, u.eff)
		}
	}
	c.info.effects[d] = &fnEffects{declared: sig.Effects, used: sortedNorm(used), known: bodyOK}
	if !bodyOK {
		return // cascade: a body with type errors may have resolved calls wrongly
	}
	r := &reporter{m: c.m}
	// E401: contracts must be pure
	seen := map[diag.Pos]bool{}
	for _, u := range c.uses {
		if u.contract && !seen[u.pos] {
			seen[u.pos] = true
			c.info.Diags.Add(diag.Diagnostic{Code: "E401", Pos: u.pos, ID: u.id, Expected: "a pure expression",
				Got: u.what + " !{" + u.eff + "}",
				Msg: "contracts must be pure, but " + u.what + " has effect " + u.eff + "; check it in the body and return an error value instead"})
		}
	}
	if sig.badEffects || d.Body == nil {
		return
	}
	// E301 and E304: used but not declared
	var missing []string
	for _, u := range c.uses {
		if !u.contract && !coveredBy(u.eff, sig.Effects) && !contains(missing, u.eff) {
			missing = append(missing, u.eff)
		}
	}
	if len(missing) > 0 {
		newEffs := normEffects(append(append([]string{}, sig.Effects...), missing...))
		fix := c.sigFix(d, newEffs)
		got := effText(sig.Effects)
		if len(sig.Effects) == 0 {
			got = "pure"
		}
		done := map[string]bool{}
		for _, u := range c.uses {
			if u.contract || done[u.eff] || !contains(missing, u.eff) {
				continue
			}
			done[u.eff] = true
			code, msg := "E301", "effect "+u.eff+" used but not declared: "+u.what+" has it; add it to the signature of "+d.Name
			if u.spawn {
				code = "E304"
				msg = "spawned call exceeds the caller's effects: " + u.what + " has effect " + u.eff + ", which " + d.Name + " does not declare"
			}
			if cap := c.m.needsCap(); cap != nil && !coveredBy(u.eff, cap) {
				msg += " (the module's needs line does not allow it either: E302)"
			}
			dg := diag.Diagnostic{Code: code, Pos: u.pos, ID: u.id, Msg: msg, Expected: effText(newEffs), Got: got, Fix: fix}
			if len(fix) > 0 {
				dg.Sum = c.m.file.Sum
			}
			c.info.Diags.Add(dg)
		}
	}
	// W305: declared but not used
	var unused []string
	for _, e := range sig.Effects {
		use := false
		for _, u := range c.uses {
			if !u.contract && covers(e, u.eff) {
				use = true
				break
			}
		}
		if !use && !contains(unused, e) {
			unused = append(unused, e)
		}
	}
	if len(unused) > 0 {
		var keep []string
		for _, e := range sig.Effects {
			if !contains(unused, e) {
				keep = append(keep, e)
			}
		}
		keep = normEffects(append(keep, missing...))
		fix := c.sigFix(d, keep)
		r.push(d)
		at := ast.Node(d)
		if d.Effects != nil {
			at = d.Effects
		}
		for _, e := range unused {
			exp := effText(keep)
			if len(keep) == 0 {
				exp = "pure"
			}
			r.report("W305", at, exp, effText(sig.Effects), fix,
				"%s declares effect %s but its body never uses it; remove it from the signature", d.Name, e)
		}
		r.pop()
	}
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// sigFix builds the fix that gives function d the effects effs: a replace of the function node
// with its text, the effect list rewritten (beak edit replaces a node with its children, so the
// body goes along unchanged).
func (c *fnCtx) sigFix(d *ast.FnDecl, effs []string) []diag.FixOp {
	if d.ID == "" {
		return nil
	}
	src := c.m.file.Src
	sp := d.Span()
	if sp.Start.Off < 0 || sp.End > len(src) {
		return nil
	}
	repl := ""
	if len(effs) > 0 {
		repl = effText(effs)
	}
	var from, to int
	if d.Effects != nil {
		es := d.Effects.Span()
		from, to = es.Start.Off, es.End
	} else {
		at := paramsEnd(src, d)
		if d.Ret != nil {
			at = d.Ret.Span().End
		}
		if at < 0 {
			return nil
		}
		from, to = at, at
	}
	if from < sp.Start.Off || to > sp.End || from > to {
		return nil
	}
	text := src[sp.Start.Off:from] + repl + src[to:sp.End]
	return []diag.FixOp{{Op: "replace", ID: d.ID, Text: dedent(text, sp.Start.Col-1)}}
}

// paramsEnd finds the offset just after the ) that closes a function's parameter list.
func paramsEnd(src string, d *ast.FnDecl) int {
	i := d.Span().Start.Off
	if n := len(d.Params); n > 0 {
		i = d.Params[n-1].Type.Span().End
	} else if j := strings.Index(src[i:], "("); j >= 0 {
		i += j + 1
	} else {
		return -1
	}
	for ; i < len(src); i++ {
		switch src[i] {
		case ')':
			return i + 1
		case ' ', '\t', '\r', '\n':
		default:
			return -1
		}
	}
	return -1
}

// needsCap gives the module's needs list as a cap, or nil when the module has no needs line
// (`needs none` gives an empty, non-nil cap).
func (m *module) needsCap() []string {
	if m.file.AST.Module == nil || m.file.AST.Module.Needs == nil {
		return nil
	}
	n := m.file.AST.Module.Needs
	out := []string{}
	if n.None {
		return out
	}
	for _, e := range n.Effects {
		out = append(out, e.Name)
	}
	return out
}

// checkNeeds checks the module's needs line (E303) and that no function declares an effect
// outside it (E302).
func (p *Program) checkNeeds(m *module) {
	mod := m.file.AST.Module
	if mod == nil || mod.Needs == nil {
		return
	}
	r := &reporter{m: m}
	r.push(mod.Needs)
	if !p.checkEffectNames(r, mod.Needs.Effects) {
		r.pop()
		return
	}
	r.pop()
	cap := m.needsCap()
	for _, d := range m.file.AST.Decls {
		fd, ok := d.(*ast.FnDecl)
		if !ok || fd.Effects == nil {
			continue
		}
		sigs := m.fns[fd.Name]
		if len(sigs) == 0 || sigs[0].Node != fd || sigs[0].badEffects {
			continue
		}
		r.push(fd)
		for _, e := range fd.Effects.List {
			if !coveredBy(e.Name, cap) {
				allowed := "needs none"
				if len(cap) > 0 {
					allowed = "needs " + strings.Join(cap, ",")
				}
				r.report("E302", e, allowed, e.Name, nil,
					"%s declares effect %s, which the module's %s does not allow: widen the needs line or move the function to another module",
					fd.Name, e.Name, allowed)
			}
		}
		r.pop()
	}
}

// ModuleEffects is what beak show --effects prints for one file.
type ModuleEffects struct {
	Module   string       `json:"module"`
	Needs    []string     `json:"needs"`    // the needs line; nil when absent
	Inferred []string     `json:"inferred"` // the union of the functions' declared effects
	Blocking bool         `json:"blocking"` // some function has a blocking effect
	Fns      []FnEffectsJ `json:"fns"`
}

// FnEffectsJ is one function's effects: declared in its signature and used by its body.
type FnEffectsJ struct {
	Name     string   `json:"name"`
	Declared []string `json:"declared"`
	Used     []string `json:"used"`
	Blocking bool     `json:"blocking"`
}

// EffectsOf summarizes a checked file's effects.
func EffectsOf(info *Info) *ModuleEffects {
	m := info.mod
	if m == nil {
		return nil
	}
	out := &ModuleEffects{Module: m.name, Needs: m.needsCap(), Inferred: []string{}, Fns: []FnEffectsJ{}}
	var all []string
	for _, d := range m.file.AST.Decls {
		fd, ok := d.(*ast.FnDecl)
		if !ok {
			continue
		}
		sigs := m.fns[fd.Name]
		if len(sigs) == 0 || sigs[0].Node != fd {
			continue
		}
		fe := FnEffectsJ{Name: fd.Name, Declared: append([]string{}, sigs[0].Effects...), Used: []string{}}
		if e := info.effects[fd]; e != nil {
			fe.Used = append(fe.Used, e.used...)
		}
		for _, e := range fe.Declared {
			if BlockingEffects[e] {
				fe.Blocking = true
			}
		}
		out.Blocking = out.Blocking || fe.Blocking
		all = append(all, fe.Declared...)
		out.Fns = append(out.Fns, fe)
	}
	out.Inferred = sortedNorm(all)
	if out.Inferred == nil {
		out.Inferred = []string{}
	}
	return out
}

// Text gives the text form of beak show --effects.
func (me *ModuleEffects) Text() string {
	var b strings.Builder
	list := func(es []string) string {
		if len(es) == 0 {
			return "pure"
		}
		return strings.Join(es, ",")
	}
	b.WriteString("module " + me.Module + " inferred " + list(me.Inferred))
	switch {
	case me.Needs == nil:
		b.WriteString(" (no needs line)")
	case len(me.Needs) == 0:
		b.WriteString(" needs none")
	default:
		b.WriteString(" needs " + strings.Join(me.Needs, ","))
	}
	b.WriteByte('\n')
	for _, f := range me.Fns {
		b.WriteString("fn " + f.Name + " " + list(f.Declared))
		if strings.Join(f.Used, ",") != strings.Join(sortedNorm(f.Declared), ",") {
			b.WriteString(" used " + list(f.Used))
		}
		if f.Blocking {
			b.WriteString(" blocking")
		}
		b.WriteByte('\n')
	}
	return b.String()
}
