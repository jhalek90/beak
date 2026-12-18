package interp

import (
	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/types"
)

// SpecInput is what a spec runs on, drawn exactly as beak test draws it (docs/semantics.md
// section 11): the seed, the forall parameter names and, per case, each parameter's value as
// JSON (json.encode's form, which json.decode reads back into the parameter's type). Emitters
// embed these cases so a target runs the same inputs without porting the generators.
type SpecInput struct {
	Seed  uint64
	Names []string
	Cases [][]string
	// Fail is set when a case could not be generated (E603 "cannot generate"); Cases then holds
	// the cases before it.
	Fail string
}

// SpecInputs draws the inputs of every spec of a module (keyed by spec name). cases <= 0 means
// the default (100); the seed is SpecSeed unless hasSeed.
func (p *Program) SpecInputs(m *Module, cases int, seed uint64, hasSeed bool) map[string]*SpecInput {
	if cases <= 0 {
		cases = 100
	}
	out := map[string]*SpecInput{}
	for _, d := range m.Info.File.AST.Decls {
		sd, ok := d.(*ast.SpecDecl)
		if !ok {
			continue
		}
		name := strLitText(sd.Name)
		in := &SpecInput{Seed: SpecSeed(m.Name, name)}
		if hasSeed {
			in.Seed = seed
		}
		var gens []types.Generator
		for _, g := range m.Info.Generators {
			if g.Spec == sd {
				gens = append(gens, g)
				in.Names = append(in.Names, g.Param.Name)
			}
		}
		rng := newSplitMix(in.Seed)
	draw:
		for c := 0; c < cases; c++ {
			row := make([]string, len(gens))
			for i, g := range gens {
				v, err := generate(g.Type, rng, c, 0)
				if err != "" {
					in.Fail = "cannot generate " + g.Param.Name + ": " + err
					break draw
				}
				row[i] = jsonEncode(v)
			}
			in.Cases = append(in.Cases, row)
		}
		out[name] = in
	}
	return out
}
