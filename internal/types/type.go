// Package types is the Beak type checker (spec.md section 7, refinements in section 10.2,
// docs/types.md): name resolution, type inference with simple local unification, refinement
// checks, match exhaustiveness, and the E2xx diagnostics with suggested fixes.
package types

import (
	"sort"
	"strings"

	"github.com/jhalek90/beak/internal/ast"
)

// Kind is the head of a type.
type Kind uint8

// Type kinds.
const (
	KErr   Kind = iota // an earlier error; unifies with everything and reports nothing
	KNever             // the type of return, break and continue; flows into any type
	KInt
	KBig
	KFloat
	KDec
	KStr
	KBool
	KUnit
	KList  // Args[0]
	KMap   // Args[0] key, Args[1] value
	KChan  // Args[0]
	KTask  // Args[0]
	KFn    // Args are the parameters, Ret the result, Effects the declared effects
	KNamed // a record or enum (Decl), with type arguments Args; Opt and Result are prelude enums
	KParam // a type parameter inside its generic definition (rigid)
	KVar   // an inference variable (V)
)

// Constraint restricts what an inference variable may stand for (prelude type parameters N and O).
type Constraint uint8

// Constraints.
const (
	CAny Constraint = iota
	COrd            // an ordered type: Int Big Float Dec Str Bool or a payload-free enum
	CNum            // a number: Int Big Float Dec
)

// Type is a Beak type. Refine holds the refinement predicates of this level (Int{>=0}).
type Type struct {
	Kind    Kind
	Args    []*Type
	Ret     *Type
	Effects []string
	Decl    *TypeDecl // KNamed
	Name    string    // KParam: the parameter name
	Refine  []*Pred
	V       *tvar // KVar
}

type tvar struct {
	id   int
	ref  *Type // the binding, once known
	cons Constraint
}

var (
	tErr   = &Type{Kind: KErr}
	tNever = &Type{Kind: KNever}
	tInt   = &Type{Kind: KInt}
	tBig   = &Type{Kind: KBig}
	tFloat = &Type{Kind: KFloat}
	tDec   = &Type{Kind: KDec}
	tStr   = &Type{Kind: KStr}
	tBool  = &Type{Kind: KBool}
	tUnit  = &Type{Kind: KUnit}
)

func listOf(t *Type) *Type   { return &Type{Kind: KList, Args: []*Type{t}} }
func mapOf(k, v *Type) *Type { return &Type{Kind: KMap, Args: []*Type{k, v}} }
func named(d *TypeDecl, args ...*Type) *Type {
	return &Type{Kind: KNamed, Decl: d, Args: args}
}

// TypeDecl is a record or enum, user-defined or from the prelude.
type TypeDecl struct {
	Name    string
	Module  string // "" for the prelude
	Params  []string
	Enum    bool
	Fields  []*FieldInfo // records
	Cases   []*CaseInfo  // enums
	Node    ast.Node
	Private bool
}

// FieldInfo is a record field or case payload field.
type FieldInfo struct {
	Name string
	Type *Type // may mention KParam of the declaration's parameters
}

// CaseInfo is an enum case.
type CaseInfo struct {
	Name   string
	Enum   *TypeDecl
	Index  int
	Fields []*FieldInfo
}

// payloadFree reports whether no case of the enum has a payload.
func (d *TypeDecl) payloadFree() bool {
	if !d.Enum {
		return false
	}
	for _, c := range d.Cases {
		if len(c.Fields) > 0 {
			return false
		}
	}
	return true
}

func (d *TypeDecl) caseNamed(n string) *CaseInfo {
	for _, c := range d.Cases {
		if c.Name == n {
			return c
		}
	}
	return nil
}

func (c *CaseInfo) fieldNamed(n string) *FieldInfo {
	for _, f := range c.Fields {
		if f.Name == n {
			return f
		}
	}
	return nil
}

func (d *TypeDecl) field(n string) *FieldInfo {
	for _, f := range d.Fields {
		if f.Name == n {
			return f
		}
	}
	return nil
}

// qualName is the name as written outside its module.
func (d *TypeDecl) qualName(from string) string {
	if d.Module == "" || from == "" || d.Module == from {
		return d.Name
	}
	return d.Module + "." + d.Name
}

// resolve follows bound inference variables.
func resolve(t *Type) *Type {
	for t != nil && t.Kind == KVar && t.V.ref != nil {
		t = t.V.ref
	}
	return t
}

// strip gives t without its top-level refinement.
func strip(t *Type) *Type {
	t = resolve(t)
	if t == nil || len(t.Refine) == 0 {
		return t
	}
	c := *t
	c.Refine = nil
	return &c
}

// withRefine gives t with extra predicates.
func withRefine(t *Type, ps []*Pred) *Type {
	if len(ps) == 0 {
		return t
	}
	t = resolve(t)
	c := *t
	c.Refine = append(append([]*Pred{}, t.Refine...), ps...)
	return &c
}

// deep gives t with every bound variable replaced by its binding (for printing and storing).
func deep(t *Type) *Type {
	t = resolve(t)
	if t == nil {
		return nil
	}
	if len(t.Args) == 0 && t.Ret == nil {
		return t
	}
	c := *t
	c.Args = make([]*Type, len(t.Args))
	for i, a := range t.Args {
		c.Args[i] = deep(a)
	}
	if t.Ret != nil {
		c.Ret = deep(t.Ret)
	}
	return &c
}

// hasVar reports whether an unbound inference variable remains in t.
func hasVar(t *Type) bool {
	t = resolve(t)
	if t == nil {
		return false
	}
	if t.Kind == KVar {
		return true
	}
	for _, a := range t.Args {
		if hasVar(a) {
			return true
		}
	}
	return t.Ret != nil && hasVar(t.Ret)
}

// isErr reports whether t is or holds an error type (so no further error is reported on it).
func isErr(t *Type) bool {
	t = resolve(t)
	if t == nil {
		return true
	}
	if t.Kind == KErr {
		return true
	}
	for _, a := range t.Args {
		if isErr(a) {
			return true
		}
	}
	return t.Ret != nil && isErr(t.Ret)
}

func isNumeric(k Kind) bool { return k == KInt || k == KBig || k == KFloat || k == KDec }

// ordered reports whether values of t have an order (spec.md 7.5).
func ordered(t *Type) bool {
	t = resolve(t)
	switch t.Kind {
	case KInt, KBig, KFloat, KDec, KStr, KBool, KErr, KNever:
		return true
	case KNamed:
		return t.Decl.payloadFree()
	case KVar:
		return t.V.cons == COrd || t.V.cons == CNum
	}
	return false
}

// noEquality gives the first part of t that has no equality (Fn, Chan, Task), or nil.
func noEquality(t *Type) *Type {
	t = resolve(t)
	if t == nil {
		return nil
	}
	switch t.Kind {
	case KFn, KChan, KTask:
		return t
	}
	for _, a := range t.Args {
		if b := noEquality(a); b != nil {
			return b
		}
	}
	if t.Kind == KNamed {
		// fields of a record or payloads of an enum
		for _, f := range t.Decl.Fields {
			if f.Type.Kind == KFn || f.Type.Kind == KChan || f.Type.Kind == KTask {
				return f.Type
			}
		}
		for _, c := range t.Decl.Cases {
			for _, f := range c.Fields {
				if f.Type.Kind == KFn || f.Type.Kind == KChan || f.Type.Kind == KTask {
					return f.Type
				}
			}
		}
	}
	return nil
}

// String gives the type in Beak text form. Unknown parts print as "_".
func (t *Type) String() string { return typeString(t, "") }

func typeString(t *Type, from string) string {
	var b strings.Builder
	writeType(&b, t, from)
	return b.String()
}

var kindNames = map[Kind]string{KInt: "Int", KBig: "Big", KFloat: "Float", KDec: "Dec", KStr: "Str",
	KBool: "Bool", KUnit: "Unit", KList: "List", KMap: "Map", KChan: "Chan", KTask: "Task"}

func writeType(b *strings.Builder, t *Type, from string) {
	t = resolve(t)
	if t == nil {
		b.WriteString("_")
		return
	}
	switch t.Kind {
	case KErr:
		b.WriteString("_")
	case KVar:
		switch t.V.cons {
		case CNum:
			b.WriteString("N")
		case COrd:
			b.WriteString("O")
		default:
			b.WriteString("_")
		}
	case KNever:
		b.WriteString("Never")
	case KParam:
		b.WriteString(t.Name)
	case KFn:
		b.WriteString("Fn(")
		for i, a := range t.Args {
			if i > 0 {
				b.WriteByte(',')
			}
			writeType(b, a, from)
		}
		b.WriteString(")->")
		r := resolve(t.Ret)
		paren := r != nil && r.Kind == KFn && len(t.Effects) > 0
		if paren {
			b.WriteByte('(')
		}
		writeType(b, t.Ret, from)
		if paren {
			b.WriteByte(')')
		}
		if len(t.Effects) > 0 {
			b.WriteString("!{" + strings.Join(t.Effects, ",") + "}")
		}
	case KNamed:
		b.WriteString(t.Decl.qualName(from))
		writeArgs(b, t.Args, from)
	default:
		b.WriteString(kindNames[t.Kind])
		writeArgs(b, t.Args, from)
	}
	if len(t.Refine) > 0 {
		b.WriteByte('{')
		for i, p := range t.Refine {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(p.Text)
		}
		b.WriteByte('}')
	}
}

func writeArgs(b *strings.Builder, args []*Type, from string) {
	if len(args) == 0 {
		return
	}
	b.WriteByte('<')
	for i, a := range args {
		if i > 0 {
			b.WriteByte(',')
		}
		writeType(b, a, from)
	}
	b.WriteByte('>')
}

// subst replaces type parameters by the types in m.
func subst(t *Type, m map[string]*Type) *Type {
	if t == nil || len(m) == 0 {
		return t
	}
	t = resolve(t)
	if t.Kind == KParam {
		if r, ok := m[t.Name]; ok {
			return withRefine(r, t.Refine)
		}
		return t
	}
	if len(t.Args) == 0 && t.Ret == nil {
		return t
	}
	c := *t
	c.Args = make([]*Type, len(t.Args))
	for i, a := range t.Args {
		c.Args[i] = subst(a, m)
	}
	c.Ret = subst(t.Ret, m)
	return &c
}

// declArgs maps a named type's parameters to its arguments.
func declArgs(t *Type) map[string]*Type {
	if t.Kind != KNamed || len(t.Decl.Params) == 0 {
		return nil
	}
	m := map[string]*Type{}
	for i, p := range t.Decl.Params {
		if i < len(t.Args) {
			m[p] = t.Args[i]
		}
	}
	return m
}

// ---- unification ----

type unifier struct {
	next int
	// consFail is set when a variable could not be bound because of its constraint (a prelude
	// N or O parameter); the caller reports it.
	consFail *Type
	cons     Constraint
}

func (u *unifier) fresh(c Constraint) *Type {
	u.next++
	return &Type{Kind: KVar, V: &tvar{id: u.next, cons: c}}
}

// unify makes a and b equal, binding variables; refinements are ignored (refinement subtyping is
// checked separately). It reports whether the types fit.
func (u *unifier) unify(a, b *Type) bool {
	a, b = resolve(a), resolve(b)
	if a == b {
		return true
	}
	if a.Kind == KErr || b.Kind == KErr {
		// an earlier error: a variable takes the error type, so it is not reported again
		if a.Kind == KVar {
			a.V.ref = tErr
		}
		if b.Kind == KVar {
			b.V.ref = tErr
		}
		return true
	}
	if a.Kind == KNever || b.Kind == KNever {
		return true
	}
	if a.Kind == KVar {
		return u.bind(a, b)
	}
	if b.Kind == KVar {
		return u.bind(b, a)
	}
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case KParam:
		return a.Name == b.Name
	case KNamed:
		if a.Decl != b.Decl {
			return false
		}
	case KFn:
		if len(a.Args) != len(b.Args) {
			return false
		}
		if !u.unify(a.Ret, b.Ret) {
			return false
		}
	}
	if len(a.Args) != len(b.Args) {
		return false
	}
	ok := true
	for i := range a.Args {
		if !u.unify(a.Args[i], b.Args[i]) {
			ok = false
		}
	}
	return ok
}

func (u *unifier) bind(v, t *Type) bool {
	if t.Kind == KVar {
		// merge constraints: the stronger one wins
		if t.V.cons < v.V.cons {
			t.V.cons = v.V.cons
		}
		v.V.ref = t
		return true
	}
	if occurs(v.V, t) {
		return false
	}
	t = strip(t)
	fail := false
	switch v.V.cons {
	case CNum:
		fail = !isNumeric(t.Kind) && t.Kind != KErr && t.Kind != KNever
	case COrd:
		fail = !ordered(t)
	}
	if fail {
		u.consFail, u.cons = t, v.V.cons
		v.V.ref = tErr
		return false
	}
	v.V.ref = t
	return true
}

func occurs(v *tvar, t *Type) bool {
	t = resolve(t)
	if t.Kind == KVar {
		return t.V == v
	}
	for _, a := range t.Args {
		if occurs(v, a) {
			return true
		}
	}
	return t.Ret != nil && occurs(v, t.Ret)
}

// sortedEffects gives effect names sorted and without duplicates.
func sortedEffects(es []string) []string {
	m := map[string]bool{}
	var out []string
	for _, e := range es {
		if !m[e] {
			m[e] = true
			out = append(out, e)
		}
	}
	sort.Strings(out)
	return out
}
