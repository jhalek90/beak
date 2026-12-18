package interp

import (
	"fmt"
	"hash/fnv"
	"strings"

	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/diag"
	"github.com/jhalek90/beak/internal/types"
)

// Options control beak test.
type Options struct {
	Cases     int    // generated cases per spec (default 100)
	Seed      uint64 // used when HasSeed
	HasSeed   bool
	Schedules int    // schedules per example that uses tasks (default 3)
	Filter    string // only examples and specs whose name contains it
	MaxSteps  int64  // step limit per example or spec case (0: none)
}

// Result is the outcome of one example or spec.
type Result struct {
	Kind  string // "example" or "spec"
	Name  string
	File  string
	Pass  bool
	Cases int    // specs: cases run
	Seed  uint64 // specs: the seed
	Diags []diag.Diagnostic
	// Outcome is "pass", or the code of the first failure (E601, a trap code, E603, E606); for
	// E603 Cause is the code of the failing line and Counterexample the shrunk input.
	Outcome        string
	Cause          string
	Counterexample string
}

// Test runs every example and spec of a module.
func (p *Program) Test(m *Module, opt Options) []Result {
	if opt.Cases <= 0 {
		opt.Cases = 100
	}
	if opt.Schedules <= 0 {
		opt.Schedules = 3
	}
	var out []Result
	for _, d := range m.Info.File.AST.Decls {
		switch d := d.(type) {
		case *ast.ExampleDecl:
			name := strLitText(d.Name)
			if opt.Filter != "" && !strings.Contains(name, opt.Filter) {
				continue
			}
			out = append(out, p.example(m, d, name, opt))
		case *ast.SpecDecl:
			name := strLitText(d.Name)
			if opt.Filter != "" && !strings.Contains(name, opt.Filter) {
				continue
			}
			out = append(out, p.spec(m, d, name, opt))
		}
	}
	return out
}

func strLitText(s *ast.StrLit) string {
	var b strings.Builder
	for _, p := range s.Parts {
		b.WriteString(p.Text)
	}
	return b.String()
}

// outcome is what one run of an example or spec case gave.
type outcome struct {
	diags []diag.Diagnostic
	used  bool   // tasks or channels were used
	sig   string // a summary to compare runs under different schedules
	code  string // the first failure's code
	line  ast.Node
	steps int64 // statements and calls evaluated
}

func (o *outcome) failed() bool { return len(o.diags) > 0 }

// runLines runs given and expect lines in a fresh interpreter. bind adds the spec's forall
// values first.
func (p *Program) runLines(m *Module, lines []ast.Stmt, names []string, vals []Value, mode int, maxSteps int64) (o *outcome) {
	in := New(p)
	in.MaxSteps = maxSteps
	in.sched = newSched(in, mode)
	e := &env{mod: m}
	for i, n := range names {
		e.bind(n, vals[i])
	}
	o = &outcome{}
	var sig strings.Builder
	file := m.Info.File.Name
	defer func() {
		r := recover()
		in.sched.finish()
		o.used = in.sched.used
		o.steps = in.Steps
		if r == nil {
			o.sig = sig.String()
			return
		}
		t, ok := r.(*Trap)
		if !ok {
			t = in.trap("E901", nil, e, "internal error in the interpreter: %v", r)
		}
		if t.Node == nil {
			t.Node = in.sched.tasks[0].line
		}
		d := trapDiag(t, file)
		o.diags = append(o.diags, d)
		if o.code == "" {
			o.code = t.Code
			o.line = t.Line
		}
		fmt.Fprintf(&sig, "trap %s %s;", t.Code, t.At())
		o.sig = sig.String()
	}()
	for _, s := range lines {
		ex, isExpect := s.(*ast.Expect)
		if !isExpect {
			in.exec(s, e)
			continue
		}
		in.setLine(s)
		var ok bool
		var got, want string
		if b, cmp := ex.Cond.(*ast.Binary); cmp && isComparison(b.Op) {
			x := in.eval(b.X, e)
			y := in.eval(b.Y, e)
			ok = in.binop(b.Op, x, y, b, e).(bool)
			got, want = Literal(x), Literal(y)
		} else {
			ok = in.eval(ex.Cond, e).(bool)
		}
		fmt.Fprintf(&sig, "%v %s;", ok, got)
		if !ok {
			d := diag.Diagnostic{Code: "E601", File: file, Pos: s.Span().Start, ID: ast.NodeBase(s).ID,
				Msg: "expect failed: " + srcOf(m, ex.Cond), Expected: want, Got: got}
			if b, _ := ex.Cond.(*ast.Binary); got != "" && b.Op == "==" {
				d.Msg += ": expected " + want + ", got " + got
			} else if got != "" {
				d.Msg += ": " + got + b.Op + want + " is false"
			}
			o.diags = append(o.diags, d)
			if o.code == "" {
				o.code = "E601"
				o.line = s
			}
		}
	}
	in.waitFrame(in.sched.tasks[0].frames[0], nil, e)
	return o
}

func isComparison(op string) bool {
	switch op {
	case "==", "!=", "<", "<=", ">", ">=":
		return true
	}
	return false
}

func trapDiag(t *Trap, file string) diag.Diagnostic {
	d := diag.Diagnostic{Code: t.Code, File: file, Msg: "trap: " + t.Msg, Expected: t.Expected, Got: t.Got}
	if t.File != "" {
		d.File = t.File
	}
	if t.Node != nil {
		d.Pos = t.Node.Span().Start
	}
	if t.Line != nil {
		d.ID = ast.NodeBase(t.Line).ID
		if d.Pos.Line == 0 {
			d.Pos = t.Line.Span().Start
		}
	}
	if d.Pos.Line == 0 {
		d.Pos = diag.Pos{Line: 1, Col: 1}
	}
	return d
}

func (p *Program) example(m *Module, d *ast.ExampleDecl, name string, opt Options) Result {
	res := Result{Kind: "example", Name: name, File: m.Info.File.Name}
	o := p.runLines(m, d.Lines, nil, nil, 0, opt.MaxSteps)
	res.Diags = o.diags
	if o.used {
		for k := 1; k < opt.Schedules; k++ {
			ok := p.runLines(m, d.Lines, nil, nil, k, opt.MaxSteps)
			if ok.sig != o.sig {
				res.Diags = append(res.Diags, diag.Diagnostic{Code: "E606", File: res.File, Pos: d.Sp.Start, ID: d.ID,
					Msg:      fmt.Sprintf("example %q gives a different result under schedule %d than under schedule 0", name, k),
					Expected: o.sig, Got: ok.sig})
				break
			}
		}
	}
	res.Pass = len(res.Diags) == 0
	res.Outcome = "pass"
	if !res.Pass {
		res.Outcome = res.Diags[0].Code
		if len(res.Diags) > 1 && res.Diags[len(res.Diags)-1].Code == "E606" {
			res.Outcome = "E606"
		}
	}
	return res
}

// SpecSeed is the default seed of a spec: FNV-1a (64 bit) of the module name, a zero byte and
// the spec name.
func SpecSeed(module, spec string) uint64 {
	h := fnv.New64a()
	h.Write([]byte(module))
	h.Write([]byte{0})
	h.Write([]byte(spec))
	return h.Sum64()
}

func (p *Program) spec(m *Module, d *ast.SpecDecl, name string, opt Options) Result {
	res := Result{Kind: "spec", Name: name, File: m.Info.File.Name}
	seed := SpecSeed(m.Name, name)
	if opt.HasSeed {
		seed = opt.Seed
	}
	res.Seed = seed
	var gens []types.Generator
	for _, g := range m.Info.Generators {
		if g.Spec == d {
			gens = append(gens, g)
		}
	}
	names := make([]string, len(gens))
	for i, g := range gens {
		names[i] = g.Param.Name
	}
	rng := newSplitMix(seed)
	for c := 0; c < opt.Cases; c++ {
		vals := make([]Value, len(gens))
		for i, g := range gens {
			v, err := generate(g.Type, rng, c, 0)
			if err != "" {
				res.Diags = append(res.Diags, diag.Diagnostic{Code: "E603", File: res.File, Pos: g.Param.Sp.Start, ID: d.ID,
					Msg: fmt.Sprintf("spec %q: cannot generate %s: %s (seed %d)", name, g.Param.Name, err, seed)})
				res.Cases = c
				res.Outcome = "E603"
				return res
			}
			vals[i] = v
		}
		o := p.runLines(m, d.Lines, names, vals, 0, opt.MaxSteps)
		res.Cases = c + 1
		if !o.failed() {
			continue
		}
		small, steps, so := p.shrink(m, d, gens, names, vals, o, opt.MaxSteps)
		var parts []string
		for i, n := range names {
			parts = append(parts, n+"="+Literal(small[i]))
		}
		first := so.diags[0]
		dg := diag.Diagnostic{Code: "E603", File: res.File, Pos: d.Sp.Start, ID: d.ID,
			Msg: fmt.Sprintf("spec %q failed for %s (seed %d, case %d, shrunk in %d steps): %s %s",
				name, strings.Join(parts, " "), seed, c+1, steps, first.Code, first.Msg),
			Expected: first.Expected, Got: first.Got}
		if so.line != nil {
			dg.Pos = so.line.Span().Start
			if id := ast.NodeBase(so.line).ID; id != "" {
				dg.ID = id
			}
		}
		res.Diags = append(res.Diags, dg)
		res.Outcome, res.Cause, res.Counterexample = "E603", first.Code, strings.Join(parts, " ")
		return res
	}
	res.Pass = true
	res.Outcome = "pass"
	return res
}

// shrink makes a failing input smaller while the spec still fails with the same code
// (docs/semantics.md section 11): greedy, first candidate that still fails wins, at most 1000
// accepted steps.
func (p *Program) shrink(m *Module, d *ast.SpecDecl, gens []types.Generator, names []string, vals []Value, o *outcome, maxSteps int64) ([]Value, int, *outcome) {
	cur := append([]Value{}, vals...)
	best := o
	steps := 0
	for steps < 1000 {
		improved := false
		for i, g := range gens {
			for _, c := range shrinkCandidates(cur[i], g.Type, 0) {
				if refineFails(c, g.Type, 0) != "" {
					continue
				}
				try := append([]Value{}, cur...)
				try[i] = c
				r := p.runLines(m, d.Lines, names, try, 0, maxSteps)
				if r.failed() && r.code == best.code {
					cur, best = try, r
					steps++
					improved = true
					break
				}
			}
			if improved {
				break
			}
		}
		if !improved {
			break
		}
	}
	return cur, steps, best
}

// RunLines runs the given lines of an example (no expects needed) and gives the value of the
// last given, for beak run.
func (p *Program) RunLines(m *Module, lines []ast.Stmt) (v Value, tr *Trap, log []string) {
	in := New(p)
	e := &env{mod: m}
	defer func() {
		if r := recover(); r != nil {
			in.sched.finish()
			t, ok := r.(*Trap)
			if !ok {
				t = in.trap("E901", nil, e, "internal error in the interpreter: %v", r)
			}
			tr = t
			log = in.fakes.log
		}
	}()
	var last string
	for _, s := range lines {
		in.exec(s, e)
		if g, ok := s.(*ast.Given); ok {
			last = g.Name
		}
	}
	in.waitFrame(in.sched.tasks[0].frames[0], nil, e)
	in.sched.finish()
	v, _ = e.lookup(last)
	return v, nil, in.fakes.log
}
