package types

import (
	"math/big"

	"github.com/jhalek90/beak/internal/ast"
)

// Contract rules (spec.md 10.1). E402 (Bool) and E403 (result outside ens) are found while
// typing; E401 (purity) comes from the effect uses (effects.go). E404 reports a contract that
// simple constant analysis proves false: a false literal, a comparison of constants, a
// comparison of a refined value with a constant that its refinement rules out (n<0 for
// n:Int{>=1}, len(xs)<0), and not/and/or of those. There is no theorem prover.

func (c *fnCtx) checkContracts(d *ast.FnDecl) {
	for _, ct := range c.contracts {
		v, known := c.constBool(ct.Cond)
		if !known || v {
			continue
		}
		c.r.push(ct)
		what := "no argument can satisfy this req, so every call fails (trap E613)"
		if ct.Ens {
			what = "no return value can satisfy this ens, so every call that returns fails (trap E614)"
		}
		c.r.report("E404", ct.Cond, "a condition that can hold", "false", nil, "contract is always false: %s", what)
		c.r.pop()
	}
}

// constBool decides a Bool expression when simple constant analysis can.
func (c *fnCtx) constBool(x ast.Expr) (val, known bool) {
	switch x := x.(type) {
	case *ast.Paren:
		return c.constBool(x.X)
	case *ast.BasicLit:
		if x.Kind == ast.LitBool {
			return x.Raw == "true", true
		}
	case *ast.Unary:
		if x.Op == "not" {
			v, k := c.constBool(x.X)
			return !v, k
		}
	case *ast.Binary:
		switch x.Op {
		case "and":
			a, ka := c.constBool(x.X)
			b, kb := c.constBool(x.Y)
			if (ka && !a) || (kb && !b) {
				return false, true
			}
			return true, ka && kb
		case "or":
			a, ka := c.constBool(x.X)
			b, kb := c.constBool(x.Y)
			if (ka && a) || (kb && b) {
				return true, true
			}
			return false, ka && kb
		case "==", "!=", "<", "<=", ">", ">=":
			return c.constCmp(x)
		}
	}
	return false, false
}

var flipOp = map[string]string{"<": ">", "<=": ">=", ">": "<", ">=": "<=", "==": "==", "!=": "!="}
var negOp = map[string]string{"<": ">=", "<=": ">", ">": "<=", ">=": "<", "==": "!=", "!=": "=="}

func (c *fnCtx) constCmp(x *ast.Binary) (val, known bool) {
	a, b := c.constOf(x.X), c.constOf(x.Y)
	if a != nil && b != nil {
		switch {
		case a.num != nil && b.num != nil:
			return cmpHolds(&Pred{Kind: ast.PredCmp, Op: x.Op, Lo: b.num}, a.num), true
		case a.str != nil && b.str != nil && (x.Op == "==" || x.Op == "!="):
			return (*a.str == *b.str) == (x.Op == "=="), true
		}
		return false, false
	}
	// a refined number against a constant
	op, other, k := x.Op, x.X, b
	if k == nil {
		op, other, k = flipOp[x.Op], x.Y, a
	}
	if k == nil || k.num == nil {
		return false, false
	}
	t := resolve(c.info.Types[other])
	if t == nil || !isNumeric(t.Kind) || len(t.Refine) == 0 {
		return false, false
	}
	p := &Pred{Kind: ast.PredCmp, Op: op, Lo: new(big.Rat).Set(k.num)}
	if implies(t.Refine, p) {
		return true, true
	}
	if implies(t.Refine, &Pred{Kind: ast.PredCmp, Op: negOp[op], Lo: p.Lo}) {
		return false, true
	}
	return false, false
}
