// Command beak is the Beak toolchain. So far (milestones M1a and M1b) it parses .beak files and
// reports syntax errors (beak check), formats them (beak fmt, beak show), keeps their node ids in
// the .beak/ids sidecar (beak sync, beak show --ids), explains error codes and prints help pages.
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/diag"
	"github.com/jhalek90/beak/internal/help"
	"github.com/jhalek90/beak/internal/parser"
	"github.com/jhalek90/beak/internal/types"
	"github.com/jhalek90/beak/internal/version"
)

// Version is the toolchain version.
const Version = version.Beak

// Exit codes (spec.md section 12).
const (
	exitOK       = 0
	exitProblems = 1
	exitUsage    = 2
	exitEnv      = 4
	exitInternal = 5
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stdout, usage)
		return exitUsage
	}
	switch args[0] {
	case "check":
		return check(args[1:], stdout, stderr)
	case "explain":
		return explain(args[1:], stdout, stderr)
	case "help", "-h", "--help", "-help":
		return helpCmd(args[1:], stdout, stderr)
	case "--version", "-version", "version":
		fmt.Fprintln(stdout, "beak", Version)
		return exitOK
	case "fmt":
		return fmtCmd(args[1:], stdout, stderr)
	case "show":
		return showCmd(args[1:], stdout, stderr)
	case "sync":
		return syncCmd(args[1:], stdout, stderr)
	case "edit":
		return editCmd(args[1:], stdout, stderr, os.Stdin)
	case "test":
		return testCmd(args[1:], stdout, stderr)
	case "run":
		return runCmd(args[1:], stdout, stderr)
	case "build":
		return buildCmd(args[1:], stdout, stderr)
	case "conformance":
		return conformanceCmd(args[1:], stdout, stderr)
	case "new", "bench", "merge":
		fmt.Fprintf(stderr, "beak %s is not implemented yet (see spec.md section 18 for the milestones)\n", args[0])
		return exitUsage
	}
	fmt.Fprintf(stderr, "beak: unknown command %q\n%s", args[0], usage)
	return exitUsage
}

const usage = `Usage: beak COMMAND [ARGS]

  check [PATH...] [--json]                report syntax, type, effect and contract errors
  fmt [PATH...] [--check] [--stdout]      rewrite files in canonical form and sync their ids
  show PATH [--ids] [--node ID]           print the canonical text, or the edit view with ids
  show PATH --effects [--json]            print each function's effects and the module's
  sync [PATH...] [--json]                 re-attach ids after text edits; update .beak/ids
  edit [FILE|-]                           apply a JSON batch of edits by node id
  test [PATH...] [--json] [--filter T]    run examples and specs (interpreter; --target python|go: generated tests)
  run FILE FUNCTION [ARG...]              call one function and print its result
  build [PATH...] [--target T] [--check]  emit dist/<target>/ (python, go; --dump-ir prints the IR)
  conformance [--target T] [--filter T]   run the conformance suite on a target
  explain CODE                            explain a diagnostic code
  help [TOPIC]                            help pages
  --version                               print the version
`

const checkUsage = `Usage: beak check [PATH...] [--json] [--dump-ast] [--dump-types]

Check every .beak file in the given files and directories (default: src/) and print diagnostics,
one per line, in checking order: syntax (E1xx); then, for a file that parses, names and types
(E2xx: refinements, match exhaustiveness; docs/types.md), effects (E3xx, W305; docs/effects.md),
contracts (E401, E404) and the static checks of examples and specs (E215, E216, E219). A
function with type errors gets no effect or contract diagnostics (they would follow from them).
For a file inside a project (a beak.toml above it), the id sidecar in .beak/ids/ must match the
file (E505 corrupt, E501 stale; a missing sidecar is only warning W509: run beak sync); when it
matches, diagnostics point at node ids and carry fixes for beak edit. A module named in a use line is read from the
same directory when it is not among the files given.

  --json         print each diagnostic as one JSON object per line
  --dump-ast     print each file's syntax tree (an S-expression) before its diagnostics
  --dump-types   print each file's checked types: definitions, bindings and runtime checks

Exit codes: 0 no errors, 1 errors found, 2 usage error, 4 a file or directory cannot be read,
5 internal error.
`

func check(args []string, stdout, stderr io.Writer) int {
	var paths []string
	jsonOut, dump, dumpTypes := false, false, false
	for _, a := range args {
		switch a {
		case "--json", "-json":
			jsonOut = true
		case "--dump-ast", "-dump-ast":
			dump = true
		case "--dump-types", "-dump-types":
			dumpTypes = true
		case "-h", "--help", "-help":
			fmt.Fprint(stdout, checkUsage)
			return exitOK
		default:
			if strings.HasPrefix(a, "-") {
				fmt.Fprintf(stderr, "beak check: unknown flag %s\n%s", a, checkUsage)
				return exitUsage
			}
			paths = append(paths, a)
		}
	}
	if len(paths) == 0 {
		paths = []string{"src"}
	}
	files, err := collect(paths)
	if err != nil {
		fmt.Fprintf(stderr, "beak check: %v\n", err)
		return exitEnv
	}
	if len(files) == 0 {
		fmt.Fprintf(stderr, "beak check: no .beak files in %s\n", strings.Join(paths, " "))
		return exitEnv
	}
	type result struct {
		name   string
		syntax []diag.Diagnostic
		side   *diag.Diagnostic
		tf     *types.File
		trunc  bool
	}
	var results []*result
	var tfiles []*types.File
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			fmt.Fprintf(stderr, "beak check: %v\n", err)
			return exitEnv
		}
		name := filepath.ToSlash(filepath.Clean(f))
		tree, dl := parser.ParseFile(name, string(src))
		if dump {
			fmt.Fprint(stdout, ast.Dump(tree, false))
		}
		res := &result{name: name, syntax: dl.Items, trunc: dl.Truncated}
		if dl.Errors() == 0 {
			d, sum := sidecarCheck(name, tree, string(src))
			res.side = d
			res.tf = &types.File{Name: name, Src: string(src), AST: tree, Sum: sum}
			tfiles = append(tfiles, res.tf)
		}
		results = append(results, res)
	}
	tfiles = addUsed(tfiles)
	infos := map[*types.File]*types.Info{}
	if len(tfiles) > 0 {
		if e := types.PreludeProblem(); e != "" {
			fmt.Fprintf(stderr, "beak check: internal error in the prelude: %s\n", e)
			return exitInternal
		}
		for _, info := range types.Check(tfiles) {
			infos[info.File] = info
		}
	}
	errors, warnings, internal, truncated := 0, 0, false, 0
	emit := func(d diag.Diagnostic) {
		printDiag(stdout, d, jsonOut)
		if d.Code == "E901" {
			internal = true
		}
		if d.IsWarning() {
			warnings++
		} else {
			errors++
		}
	}
	for _, res := range results {
		for _, d := range res.syntax {
			emit(d)
		}
		if res.side != nil {
			emit(*res.side)
		}
		if info := infos[res.tf]; info != nil {
			if dumpTypes {
				fmt.Fprint(stdout, types.Dump(info, true))
			}
			for _, d := range info.Diags.Items {
				emit(d)
			}
			if info.Diags.Truncated {
				res.trunc = true
			}
		}
		if res.trunc {
			truncated++
			fmt.Fprintf(stderr, "beak check: %s: stopped after %d errors\n", res.name, diag.MaxErrors)
		}
	}
	if !jsonOut {
		w := ""
		if warnings > 0 {
			w = fmt.Sprintf(", %d warning(s)", warnings)
		}
		fmt.Fprintf(stderr, "beak check: %d file(s), %d error(s)%s\n", len(files), errors, w)
	}
	switch {
	case internal:
		return exitInternal
	case errors > 0:
		return exitProblems
	}
	return exitOK
}

// addUsed adds the modules named in use lines that are not among the files: each is read from
// the directory of the file that uses it. Their own diagnostics are not reported.
func addUsed(tfiles []*types.File) []*types.File {
	have := map[string]bool{}
	for _, f := range tfiles {
		if f.AST.Module != nil {
			have[filepath.Dir(f.Name)+"/"+f.AST.Module.Name] = true
		}
	}
	for i := 0; i < len(tfiles); i++ {
		dir := filepath.Dir(tfiles[i].Name)
		for _, u := range tfiles[i].AST.Uses {
			key := dir + "/" + u.Name
			if have[key] {
				continue
			}
			have[key] = true
			path := filepath.ToSlash(filepath.Join(dir, u.Name+".beak"))
			src, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			if tree, dl := parser.ParseFile(path, string(src)); dl.Errors() == 0 {
				tfiles = append(tfiles, &types.File{Name: path, Src: string(src), AST: tree})
			}
		}
	}
	return tfiles
}

// collect expands directories to the .beak files under them, sorted.
func collect(paths []string) ([]string, error) {
	var out []string
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			out = append(out, p)
			continue
		}
		var found []string
		err = filepath.WalkDir(p, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && path != p && (d.Name() == ".beak" || d.Name() == "dist" || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			if !d.IsDir() && strings.HasSuffix(d.Name(), ".beak") {
				found = append(found, path)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		sort.Strings(found)
		out = append(out, found...)
	}
	return out, nil
}

func explain(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "Usage: beak explain CODE   (for example: beak explain E107)")
		return exitUsage
	}
	code := strings.ToUpper(args[0])
	in, ok := diag.Lookup(code)
	if !ok {
		fmt.Fprintf(stderr, "beak explain: unknown code %s\n", args[0])
		return exitUsage
	}
	fmt.Fprintf(stdout, "%s: %s\n", in.Code, in.Title)
	if in.Explain != "" {
		fmt.Fprintf(stdout, "\n%s\n", in.Explain)
	}
	if !implemented[in.Checked] {
		fmt.Fprintf(stdout, "\nNot checked yet: planned for milestone %s.\n", in.Checked)
	}
	if in.Wrong != "" {
		fmt.Fprintf(stdout, "\nWrong:\n%s\n", indent(in.Wrong))
	}
	if in.Right != "" {
		fmt.Fprintf(stdout, "\nRight:\n%s\n", indent(in.Right))
	}
	return exitOK
}

// implemented lists the milestones whose checks the toolchain runs.
var implemented = map[string]bool{"M1a": true, "M1b": true, "M2a": true}

func indent(s string) string {
	return "  " + strings.ReplaceAll(s, "\n", "\n  ")
}

func helpCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stdout, usage)
		fmt.Fprintf(stdout, "\nHelp topics (beak help TOPIC): %s\n", strings.Join(help.Topics(), ", "))
		return exitOK
	}
	name := args[0]
	if name == "check" {
		fmt.Fprint(stdout, checkUsage)
		return exitOK
	}
	text, ok := help.Topic(name)
	if !ok {
		fmt.Fprintf(stderr, "beak help: unknown topic %q (topics: %s)\n", name, strings.Join(help.Topics(), ", "))
		return exitUsage
	}
	fmt.Fprint(stdout, text)
	return exitOK
}
