// Package conform runs the conformance suite (testdata/conformance, docs/conformance.md) on an
// emitter: it lowers every program to the IR, emits the target code, compiles and runs the
// examples with the target toolchain and compares each outcome with manifest.txt. Programs that
// need features the target does not have yet are reported as deferred, by a rule on the IR.
package conform

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jhalek90/beak/internal/emit"
	"github.com/jhalek90/beak/internal/interp"
	"github.com/jhalek90/beak/internal/ir"
	"github.com/jhalek90/beak/internal/parser"
	"github.com/jhalek90/beak/internal/types"
)

// Target is an emitter that can also run its output.
type Target interface {
	emit.Emitter
	emit.Runner
}

// Report is the result of one run.
type Report struct {
	Toolchain string
	Passed    []string // manifest lines that matched
	Failed    []string // "expected LINE, got OUTCOME"
	Deferred  []string // manifest lines not run, with the reason
	Files     []emit.File
}

// Options select what runs.
type Options struct {
	Dir     string // the suite directory (testdata/conformance)
	Out     string // where to write the target files (a temporary directory when empty)
	Filter  string // only files whose name contains this text
	Version string // beak version for file headers
}

// Package is the target package name the suite is emitted into.
const Package = "conformance"

// Deferral gives why a module cannot run on a target, or "" when it can. The Python (M4b) and
// Go (M5) targets run everything (effects, fakes, tasks and specs), so nothing is deferred; the
// hook stays for targets under construction (C# M6).
func Deferral(m *ir.Module) string { return "" }

// SpecInputs draws the inputs of every spec in infos with the reference interpreter's
// generators (cases per spec: 0 means 100), for emit.Config.Specs.
func SpecInputs(infos []*types.Info, cases int) map[string]*emit.SpecInput {
	return SpecInputsWith(infos, cases, 0, false)
}

// SpecInputsWith is SpecInputs with a fixed seed for every spec when hasSeed (beak test --seed).
func SpecInputsWith(infos []*types.Info, cases int, seed uint64, hasSeed bool) map[string]*emit.SpecInput {
	p := interp.NewProgram(infos)
	out := map[string]*emit.SpecInput{}
	for _, m := range p.Order {
		for name, in := range p.SpecInputs(m, cases, seed, hasSeed) {
			out[emit.SpecKey(m.Name, name)] = &emit.SpecInput{Seed: in.Seed, Names: in.Names, Cases: in.Cases, Fail: in.Fail}
		}
	}
	return out
}

// Load parses and checks every .beak file of dir (each must check without errors) and lowers
// them to the IR.
func Load(dir string) (*ir.Program, error) {
	p, _, err := LoadInfos(dir)
	return p, err
}

// LoadInfos is Load that also gives the checked modules.
func LoadInfos(dir string) (*ir.Program, []*types.Info, error) {
	names, err := filepath.Glob(filepath.Join(dir, "*.beak"))
	if err != nil {
		return nil, nil, err
	}
	sort.Strings(names)
	var files []*types.File
	for _, n := range names {
		src, err := os.ReadFile(n)
		if err != nil {
			return nil, nil, err
		}
		name := filepath.Base(n)
		tree, dl := parser.ParseFile(name, string(src))
		if dl.Errors() > 0 {
			return nil, nil, fmt.Errorf("%s", dl.Items[0].Text())
		}
		files = append(files, &types.File{Name: name, Src: string(src), AST: tree})
	}
	infos := types.Check(files)
	for _, info := range infos {
		for _, d := range info.Diags.Items {
			if !d.IsWarning() {
				return nil, nil, fmt.Errorf("%s", d.Text())
			}
		}
	}
	p, err := ir.Lower(infos)
	return p, infos, err
}

// Manifest reads manifest.txt: the expected outcome per line key file|kind|name.
func Manifest(dir string) (keys []string, want map[string]string, err error) {
	data, err := os.ReadFile(filepath.Join(dir, "manifest.txt"))
	if err != nil {
		return nil, nil, err
	}
	want = map[string]string{}
	for _, l := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		if l == "" || strings.HasPrefix(l, "--") {
			continue
		}
		parts := strings.SplitN(l, "|", 4)
		if len(parts) < 4 {
			continue
		}
		key := parts[0] + "|" + parts[1] + "|" + parts[2]
		keys = append(keys, key)
		want[key] = parts[3]
	}
	return keys, want, nil
}

// Run builds and runs the suite on a target.
func Run(t Target, opt Options) (*Report, error) {
	rep := &Report{}
	v, err := t.Toolchain()
	if err != nil {
		return nil, err
	}
	rep.Toolchain = v
	prog, infos, err := LoadInfos(opt.Dir)
	if err != nil {
		return nil, err
	}
	keys, want, err := Manifest(opt.Dir)
	if err != nil {
		return nil, err
	}
	deferred := map[string]string{} // file -> reason
	run := &ir.Program{}
	for _, m := range prog.Modules {
		file := filepath.Base(m.File)
		if opt.Filter != "" && !strings.Contains(file, opt.Filter) {
			deferred[file] = "filtered out"
			continue
		}
		if why := Deferral(m); why != "" {
			deferred[file] = why
			continue
		}
		run.Modules = append(run.Modules, m)
	}
	cfg := emit.Config{Package: Package, Version: opt.Version, Specs: SpecInputs(infos, 0)}
	files, err := t.Emit(run, cfg)
	if err != nil {
		return nil, err
	}
	files = append(files, t.Runtime(cfg)...)
	rep.Files = files
	out := opt.Out
	if out == "" {
		tmp, err := os.MkdirTemp("", "beak-conformance-")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(tmp)
		out = tmp
	}
	if err := Write(out, files); err != nil {
		return nil, err
	}
	if err := t.Compile(out, files); err != nil {
		return nil, err
	}
	lines, err := t.RunExamples(out, cfg)
	if err != nil {
		return nil, err
	}
	got := map[string]string{}
	for _, l := range lines {
		parts := strings.SplitN(l, "|", 4)
		if len(parts) == 4 {
			got[parts[0]+"|"+parts[1]+"|"+parts[2]] = parts[3]
		}
	}
	for _, k := range keys {
		file, kind, _ := strings.Cut(k, "|")
		kind, _, _ = strings.Cut(kind, "|")
		line := k + "|" + want[k]
		if why, ok := deferred[file]; ok {
			if why != "filtered out" {
				rep.Deferred = append(rep.Deferred, line+"  (deferred: "+why+")")
			}
			continue
		}
		g, ok := got[k]
		switch {
		case !ok:
			rep.Failed = append(rep.Failed, line+"  (not run)")
		case kind == "spec" && specOutcome(g) != specOutcome(want[k]):
			rep.Failed = append(rep.Failed, line+"  (got "+g+")")
		case kind != "spec" && outcome(g) != want[k]:
			rep.Failed = append(rep.Failed, line+"  (got "+g+")")
		default:
			rep.Passed = append(rep.Passed, line)
		}
	}
	return rep, nil
}

// specOutcome gives the comparable part of a spec outcome: "pass", or "E603 CAUSE" without the
// counterexample (targets run the same cases but do not shrink, so their input differs).
func specOutcome(s string) string {
	s, _, _ = strings.Cut(s, "|")
	return strings.TrimSpace(s)
}

// outcome gives the code part of a reported outcome ("E615 message" -> "E615").
func outcome(s string) string {
	code, _, _ := strings.Cut(s, " ")
	return code
}

// Write writes files under dir.
func Write(dir string, files []emit.File) error {
	for _, f := range files {
		p := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, f.Data, 0o644); err != nil {
			return err
		}
	}
	return nil
}
