package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/diag"
	"github.com/jhalek90/beak/internal/ids"
	"github.com/jhalek90/beak/internal/interp"
	"github.com/jhalek90/beak/internal/parser"
	"github.com/jhalek90/beak/internal/types"
)

const testUsage = `Usage: beak test [PATH...] [--json] [--filter TEXT] [--seed N] [--cases N] [--schedules N]
                 [--target python|go]

Check the .beak files in the given files and directories (default: src/), then run every example
and spec on the reference interpreter with deterministic fakes (docs/semantics.md). A file with
check errors does not run. A failing expect is E601 (expected and got in text form), a trap is
reported with its code (E611 to E617, E604), a spec counterexample is E603 with the shrunk input
and the seed, and an example whose result depends on the task schedule is E606.

  --json          print diagnostics and one result object per example or spec as JSON lines
  --filter TEXT   run only the examples and specs whose name contains TEXT
  --seed N        use seed N for every spec (default: derived from the module and spec name)
  --cases N       generated cases per spec (default 100, or cases=N under [test] in beak.toml)
  --schedules N   schedules per example that uses tasks (default 3)
  --target T      python or go: build the files for the target into a temporary directory and
                  run the generated tests there instead (python: unittest, needs Python 3.10+;
                  go: go test, needs Go 1.22+); specs run the interpreter's generated cases
                  without shrinking, so a counterexample is the first failing case

Exit codes: 0 all passed, 1 check errors or failures, 2 usage error, 4 a file cannot be read,
5 internal error.
`

// checkedProgram parses and checks files and gives the infos of the named files (not of modules
// added from use lines). Check diagnostics are printed; errors counts them.
func checkedProgram(cmd string, paths []string, jsonOut bool, stdout, stderr io.Writer) (all, mine []*types.Info, errors int, code int) {
	files, err := collect(paths)
	if err != nil {
		fmt.Fprintf(stderr, "beak %s: %v\n", cmd, err)
		return nil, nil, 0, exitEnv
	}
	if len(files) == 0 {
		fmt.Fprintf(stderr, "beak %s: no .beak files in %s\n", cmd, strings.Join(paths, " "))
		return nil, nil, 0, exitEnv
	}
	var tfiles []*types.File
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			fmt.Fprintf(stderr, "beak %s: %v\n", cmd, err)
			return nil, nil, 0, exitEnv
		}
		name := filepath.ToSlash(filepath.Clean(f))
		tree, dl := parser.ParseFile(name, string(src))
		for _, d := range dl.Items {
			printDiag(stdout, d, jsonOut)
			if !d.IsWarning() {
				errors++
			}
		}
		if dl.Errors() > 0 {
			continue
		}
		d, sum := sidecarCheck(name, tree, string(src))
		if d != nil && !d.IsWarning() {
			printDiag(stdout, *d, jsonOut)
			errors++
		}
		tfiles = append(tfiles, &types.File{Name: name, Src: string(src), AST: tree, Sum: sum})
	}
	n := len(tfiles)
	tfiles = addUsed(tfiles)
	if len(tfiles) == 0 {
		return nil, nil, errors, exitOK
	}
	if e := types.PreludeProblem(); e != "" {
		fmt.Fprintf(stderr, "beak %s: internal error in the prelude: %s\n", cmd, e)
		return nil, nil, errors, exitInternal
	}
	all = types.Check(tfiles)
	for i, info := range all {
		bad := false
		for _, d := range info.Diags.Items {
			if d.IsWarning() {
				continue
			}
			bad = true
			if i < n {
				printDiag(stdout, d, jsonOut)
				errors++
			}
		}
		if i < n && !bad {
			mine = append(mine, info)
		}
	}
	return all, mine, errors, exitOK
}

// testCases reads cases=N under [test] in the beak.toml above dir (0 when absent).
func testCases(dir string) int {
	root, err := ids.FindRoot(dir)
	if err != nil {
		return 0
	}
	f, err := os.Open(filepath.Join(root, "beak.toml"))
	if err != nil {
		return 0
	}
	defer f.Close()
	section := ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			section = strings.Trim(line, "[] ")
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok && section == "test" && strings.TrimSpace(k) == "cases" {
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
				return n
			}
		}
	}
	return 0
}

type testResultJSON struct {
	Test  string `json:"test"`
	File  string `json:"file"`
	Name  string `json:"name"`
	Pass  bool   `json:"pass"`
	Cases int    `json:"cases,omitempty"`
	Seed  string `json:"seed,omitempty"`
}

func testCmd(args []string, stdout, stderr io.Writer) int {
	var paths []string
	opt := interp.Options{}
	jsonOut := false
	casesSet := false
	target := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		val := func() (string, bool) {
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "beak test: %s needs a value\n%s", a, testUsage)
				return "", false
			}
			i++
			return args[i], true
		}
		num := func() (uint64, bool) {
			v, ok := val()
			if !ok {
				return 0, false
			}
			n, err := strconv.ParseUint(v, 10, 64)
			if err != nil {
				fmt.Fprintf(stderr, "beak test: %s needs a number, got %q\n", a, v)
				return 0, false
			}
			return n, true
		}
		switch a {
		case "--json", "-json":
			jsonOut = true
		case "--filter", "-filter":
			v, ok := val()
			if !ok {
				return exitUsage
			}
			opt.Filter = v
		case "--seed", "-seed":
			n, ok := num()
			if !ok {
				return exitUsage
			}
			opt.Seed, opt.HasSeed = n, true
		case "--cases", "-cases":
			n, ok := num()
			if !ok || n == 0 {
				return exitUsage
			}
			opt.Cases, casesSet = int(n), true
		case "--schedules", "-schedules":
			n, ok := num()
			if !ok || n == 0 {
				return exitUsage
			}
			opt.Schedules = int(n)
		case "--target", "-target":
			v, ok := val()
			if !ok {
				return exitUsage
			}
			if v != "python" && v != "go" {
				fmt.Fprintf(stderr, "beak test: --target %s: only python and go can run generated tests\n", v)
				return exitUsage
			}
			target = v
		case "-h", "--help", "-help":
			fmt.Fprint(stdout, testUsage)
			return exitOK
		default:
			if strings.HasPrefix(a, "-") {
				fmt.Fprintf(stderr, "beak test: unknown flag %s\n%s", a, testUsage)
				return exitUsage
			}
			paths = append(paths, a)
		}
	}
	if len(paths) == 0 {
		paths = []string{"src"}
	}
	if !casesSet {
		dir := paths[0]
		if st, err := os.Stat(dir); err == nil && !st.IsDir() {
			dir = filepath.Dir(dir)
		}
		opt.Cases = testCases(dir)
	}
	all, mine, errors, code := checkedProgram("test", paths, jsonOut, stdout, stderr)
	if code != exitOK {
		return code
	}
	if target != "" {
		return testTarget(target, all, mine, errors, opt, jsonOut, stdout, stderr)
	}
	prog := interp.NewProgram(all)
	examples, specs, failed, internal := 0, 0, 0, false
	for _, info := range mine {
		m := prog.Mods[info.File.AST.Module.Name]
		if m == nil || m.Info != info {
			continue
		}
		results := prog.Test(m, opt)
		fe, fs, ff := 0, 0, 0
		for _, r := range results {
			if r.Kind == "example" {
				fe++
			} else {
				fs++
			}
			if !r.Pass {
				ff++
			}
			for _, d := range r.Diags {
				printDiag(stdout, d, jsonOut)
				if d.Code == "E901" {
					internal = true
				}
			}
			if jsonOut {
				j := testResultJSON{Test: r.Kind, File: r.File, Name: r.Name, Pass: r.Pass, Cases: r.Cases}
				if r.Kind == "spec" {
					j.Seed = strconv.FormatUint(r.Seed, 10)
				}
				b, _ := json.Marshal(j)
				fmt.Fprintln(stdout, string(b))
			}
		}
		examples += fe
		specs += fs
		failed += ff
		if !jsonOut {
			status := "ok  "
			if ff > 0 {
				status = "FAIL"
			}
			fmt.Fprintf(stdout, "%s %s: %d example(s), %d spec(s), %d failed\n", status, info.File.Name, fe, fs, ff)
		}
	}
	if !jsonOut {
		fmt.Fprintf(stderr, "beak test: %d example(s), %d spec(s), %d failed, %d check error(s)\n", examples, specs, failed, errors)
	}
	switch {
	case internal:
		return exitInternal
	case errors > 0 || failed > 0:
		return exitProblems
	}
	return exitOK
}

const runUsage = `Usage: beak run FILE FUNCTION [ARG...]

Call one function of FILE on the reference interpreter, with the default fakes, and print the
text form of its result (and the lines captured by log.info, after "log:"). Each ARG is a Beak
expression, such as 3, "a", [1,2] or Policy{max_attempts:3,base_ms:100,cap_ms:1000}. A trap is
printed as a diagnostic.

Exit codes: 0 done, 1 check errors or a trap, 2 usage error, 4 the file cannot be read.
`

func runCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Fprint(stdout, runUsage)
		return exitOK
	}
	if len(args) < 2 {
		fmt.Fprint(stderr, runUsage)
		return exitUsage
	}
	file, fn := args[0], args[1]
	src, err := os.ReadFile(file)
	if err != nil {
		fmt.Fprintf(stderr, "beak run: %v\n", err)
		return exitEnv
	}
	// the call becomes the given line of an extra example, so it is checked like any other
	call := fn + "(" + strings.Join(args[2:], ",") + ")"
	text := strings.TrimRight(string(src), "\r\n ") + "\n\nexample \"beak run\"\n  given beak_run_result=" + call + "\n  expect true\n"
	name := filepath.ToSlash(filepath.Clean(file))
	tree, dl := parser.ParseFile(name, text)
	if dl.Errors() > 0 {
		for _, d := range dl.Items {
			printDiag(stdout, d, false)
		}
		return exitProblems
	}
	tfiles := addUsed([]*types.File{{Name: name, Src: text, AST: tree}})
	infos := types.Check(tfiles)
	bad := false
	for _, d := range infos[0].Diags.Items {
		if !d.IsWarning() {
			printDiag(stdout, d, false)
			bad = true
		}
	}
	if bad {
		return exitProblems
	}
	prog := interp.NewProgram(infos)
	m := prog.Mods[tree.Module.Name]
	var ex *ast.ExampleDecl
	for _, d := range tree.Decls {
		if e, ok := d.(*ast.ExampleDecl); ok {
			ex = e
		}
	}
	v, trap, log := prog.RunLines(m, ex.Lines)
	for _, l := range log {
		fmt.Fprintln(stdout, "log: "+l)
	}
	if trap != nil {
		printDiag(stdout, diag.Diagnostic{Code: trap.Code, File: name, Pos: trapPos(trap), Msg: "trap: " + trap.Msg,
			Expected: trap.Expected, Got: trap.Got}, false)
		return exitProblems
	}
	fmt.Fprintln(stdout, interp.Literal(v))
	return exitOK
}

func trapPos(t *interp.Trap) diag.Pos {
	if t.Node != nil {
		return t.Node.Span().Start
	}
	return diag.Pos{Line: 1, Col: 1}
}
