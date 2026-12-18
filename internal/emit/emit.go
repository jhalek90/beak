// Package emit defines the interface every Beak target emitter implements (docs/emitters.md,
// spec.md section 15) and the registry of targets. An emitter turns the IR (internal/ir) into
// target source files; it is a pure function of its input.
package emit

import (
	"fmt"
	"sort"

	"github.com/jhalek90/beak/internal/ir"
)

// File is one generated file. Path is relative to dist/<target>/ and uses forward slashes.
type File struct {
	Path string
	Data []byte
}

// Config is what an emitter needs besides the IR.
type Config struct {
	Package string // the target package (Python package, Go module path tail, C# namespace)
	Version string // the beak version, written into every file header
	// NoContracts leaves out req, ens and refinement checks (beak.toml [build] contracts=false,
	// D10). Overflow, division and conversion traps stay.
	NoContracts bool
	// Specs holds the inputs of every spec, keyed by SpecKey(module, spec name): drawn by the
	// reference interpreter's generators so every target runs the same cases. A spec without an
	// entry runs no cases.
	Specs map[string]*SpecInput
}

// SpecInput is the embedded input of one spec (docs/semantics.md section 11).
type SpecInput struct {
	Seed  uint64
	Names []string   // the forall parameters
	Cases [][]string // per case, each parameter's value as JSON (json.encode's form)
	Fail  string     // set when a case could not be generated (E603); Cases holds those before it
}

// SpecKey is the key of a spec in Config.Specs.
func SpecKey(module, spec string) string { return module + "\x00" + spec }

// Emitter is one target.
type Emitter interface {
	// Target is the target name used by --target and beak.toml: go, python, csharp.
	Target() string
	// MinVersion names the oldest target toolchain the generated code supports.
	MinVersion() string
	// Runtime gives the runtime library files the generated code imports (copied into dist/).
	Runtime(cfg Config) []File
	// Emit generates the target files for a program: one target module per Beak module plus a
	// package file, with each module's examples as a runnable test entry point. Emit is
	// deterministic: the same program and config give byte-identical files.
	Emit(p *ir.Program, cfg Config) ([]File, error)
}

// Runner is implemented by emitters whose generated code beak can run itself (the conformance
// harness, docs/conformance.md, and later beak build --verify). It needs the target toolchain.
type Runner interface {
	// Toolchain finds the target toolchain and gives its version text, or an error.
	Toolchain() (string, error)
	// Compile checks every generated file under dir (dist/<target>) with the toolchain.
	Compile(dir string, files []File) error
	// RunExamples runs the examples of every module of the package in dir and gives one
	// manifest line per example: file|example|name|outcome (docs/conformance.md).
	RunExamples(dir string, cfg Config) ([]string, error)
}

// known lists every target name beak recognizes, implemented or not.
var known = []string{"csharp", "go", "python"}

var registry = map[string]Emitter{}

// Register adds an emitter (from an init function).
func Register(e Emitter) { registry[e.Target()] = e }

// ErrNotImplemented is returned for a known target without an emitter yet.
type ErrNotImplemented struct{ Target string }

func (e *ErrNotImplemented) Error() string {
	return fmt.Sprintf("target %s is not implemented yet (see spec.md section 18: Go is M5, C# is M6)", e.Target)
}

// Lookup gives the emitter for a target name.
func Lookup(name string) (Emitter, error) {
	if e, ok := registry[name]; ok {
		return e, nil
	}
	for _, k := range known {
		if k == name {
			return nil, &ErrNotImplemented{Target: name}
		}
	}
	return nil, fmt.Errorf("unknown target %q (known: %v)", name, known)
}

// Known gives every recognized target name, sorted.
func Known() []string { return append([]string{}, known...) }

// Implemented gives the names of the registered targets, sorted.
func Implemented() []string {
	var out []string
	for k := range registry {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
