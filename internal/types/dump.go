package types

import (
	"fmt"
	"sort"
	"strings"

	"github.com/jhalek90/beak/internal/ast"
)

// Dump prints the checked types of a file, one definition per line, for tests and
// `beak check --dump-types`: records and enums with their resolved fields, aliases, function
// signatures, and under each definition its bindings (parameters, let, var, for, given) with
// their inferred types. With positions, it also lists the runtime refinement checks the checker
// inserted ("check line:col Type"). The format is stable.
func Dump(info *Info, positions bool) string {
	var b strings.Builder
	m := info.mod
	if m == nil {
		return ""
	}
	fmt.Fprintf(&b, "module %s\n", m.name)
	ts := func(t *Type) string { return typeString(t, m.name) }
	for _, d := range m.file.AST.Decls {
		switch d := d.(type) {
		case *ast.TypeDecl:
			if a := m.aliases[d.Name]; a != nil && a.decl == d {
				fmt.Fprintf(&b, "type %s%s = %s\n", d.Name, params(d.Params), ts(a.resolved))
				continue
			}
			td := m.types[d.Name]
			if td == nil || td.Node != d {
				continue
			}
			var fs []string
			for _, f := range td.Fields {
				fs = append(fs, f.Name+":"+ts(f.Type))
			}
			fmt.Fprintf(&b, "type %s%s {%s}\n", d.Name, params(d.Params), strings.Join(fs, ","))
		case *ast.EnumDecl:
			td := m.types[d.Name]
			if td == nil || td.Node != d {
				continue
			}
			var cs []string
			for _, ci := range td.Cases {
				s := ci.Name
				if len(ci.Fields) > 0 {
					var fs []string
					for _, f := range ci.Fields {
						fs = append(fs, f.Name+":"+ts(f.Type))
					}
					s += "(" + strings.Join(fs, ",") + ")"
				}
				cs = append(cs, s)
			}
			fmt.Fprintf(&b, "enum %s%s %s\n", d.Name, params(d.Params), strings.Join(cs, "|"))
		case *ast.FnDecl:
			sigs := m.fns[d.Name]
			if len(sigs) == 0 || sigs[0].Node != d {
				continue
			}
			s := sigs[0]
			var ps []string
			for i, n := range s.PNames {
				ps = append(ps, n+":"+ts(s.Params[i]))
			}
			eff := ""
			if len(s.Effects) > 0 {
				eff = "!{" + strings.Join(s.Effects, ",") + "}"
			}
			fmt.Fprintf(&b, "fn %s%s(%s)->%s%s\n", d.Name, params(d.TParams), strings.Join(ps, ","), ts(s.Ret), eff)
			dumpBinds(&b, info, d, ts)
		case *ast.ExampleDecl:
			fmt.Fprintf(&b, "example %s\n", d.Name.Raw)
			dumpBinds(&b, info, d, ts)
		case *ast.SpecDecl:
			fmt.Fprintf(&b, "spec %s\n", d.Name.Raw)
			dumpBinds(&b, info, d, ts)
		}
	}
	if positions && len(info.Checks) > 0 {
		type chk struct {
			off  int
			line string
		}
		var cs []chk
		for x, t := range info.Checks {
			p := x.Span().Start
			cs = append(cs, chk{p.Off, fmt.Sprintf("check %s %s", p, ts(t))})
		}
		sort.Slice(cs, func(i, j int) bool { return cs[i].off < cs[j].off })
		for _, c := range cs {
			b.WriteString(c.line + "\n")
		}
	}
	return b.String()
}

func dumpBinds(b *strings.Builder, info *Info, d ast.Node, ts func(*Type) string) {
	for _, bd := range info.binds[d] {
		fmt.Fprintf(b, "  %s %s:%s\n", bd.kind, bd.name, ts(bd.typ))
	}
}

func params(ps []string) string {
	if len(ps) == 0 {
		return ""
	}
	return "<" + strings.Join(ps, ",") + ">"
}
