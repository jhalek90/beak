package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/jhalek90/beak/internal/conform"
	"github.com/jhalek90/beak/internal/emit"
	_ "github.com/jhalek90/beak/internal/emit/golang" // registers the go target
	_ "github.com/jhalek90/beak/internal/emit/python" // registers the python target
	"github.com/jhalek90/beak/internal/ids"
	"github.com/jhalek90/beak/internal/ir"
)

const buildUsage = `Usage: beak build [PATH...] [--target python|go|csharp|all] [--check] [--dump-ir]
                  [--out DIR] [--package NAME] [--no-test]

Check the .beak files in the given files and directories (default: src/) and their id sidecars,
run their examples and specs on the reference interpreter (as beak test), lower them to the IR
(docs/ir.md) and emit dist/<target>/ for each target: the targets in beak.toml ([project] targets), or the one named.
Nothing is written unless everything passes. The output goes to dist/ next to beak.toml, or to
dist/ in the current directory outside a project (--out DIR changes it). The package is the
project name, else the name of the first directory given (--package NAME changes it).
dist/python/ holds the package, beak_rt.py, tests/ (one unittest test per example and spec, with
the specs' generated cases embedded), README.md and pyproject.toml; dist/go/ holds a Go module
(go.mod, one package per Beak module with its go tests, the runtime package beakrt/, main.go). beak.toml [build]
contracts=false leaves out req, ens and refinement checks (D10).

  --target T     python, go (implemented), csharp (not implemented yet), or all implemented targets
  --check        compare instead of writing; exit 1 when dist/ is stale (for CI)
  --dump-ir      print the IR of the given files and stop
  --no-test      skip running the examples and specs first
  --out DIR      the dist directory
  --package NAME the target package name

Exit codes: 0 built (or up to date), 1 check or test failures or a stale dist/, 2 usage error or a
target that is not implemented yet, 4 a file cannot be read or written, 5 internal error.
`

type beakProject struct {
	root        string
	name        string
	targets     []string
	noContracts bool // [build] contracts = false (D10)
}

// readProject reads [project] name and targets from the beak.toml at or above dir.
func readProject(dir string) *beakProject {
	root, err := ids.FindRoot(dir)
	if err != nil {
		return nil
	}
	p := &beakProject{root: root}
	f, err := os.Open(filepath.Join(root, "beak.toml"))
	if err != nil {
		return p
	}
	defer f.Close()
	section := ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if i := strings.Index(line, "#"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		if strings.HasPrefix(line, "[") {
			section = strings.Trim(line, "[] ")
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if section == "build" && k == "contracts" {
			p.noContracts = v == "false"
		}
		if section != "project" {
			continue
		}
		switch k {
		case "name":
			p.name = strings.Trim(v, `"`)
		case "targets":
			for _, t := range strings.Split(strings.Trim(v, "[]"), ",") {
				if t = strings.Trim(strings.TrimSpace(t), `"`); t != "" {
					p.targets = append(p.targets, t)
				}
			}
		}
	}
	return p
}

func buildCmd(args []string, stdout, stderr io.Writer) int {
	var paths []string
	target, out, pkg := "", "", ""
	check, dumpIR, noTest := false, false, false
	for i := 0; i < len(args); i++ {
		a := args[i]
		val := func() (string, bool) {
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "beak build: %s needs a value\n%s", a, buildUsage)
				return "", false
			}
			i++
			return args[i], true
		}
		switch a {
		case "--target", "-target":
			v, ok := val()
			if !ok {
				return exitUsage
			}
			target = v
		case "--out", "-out":
			v, ok := val()
			if !ok {
				return exitUsage
			}
			out = v
		case "--package", "-package":
			v, ok := val()
			if !ok {
				return exitUsage
			}
			pkg = v
		case "--check", "-check":
			check = true
		case "--dump-ir", "-dump-ir":
			dumpIR = true
		case "--no-test", "-no-test":
			noTest = true
		case "-h", "--help", "-help":
			fmt.Fprint(stdout, buildUsage)
			return exitOK
		default:
			if strings.HasPrefix(a, "-") {
				fmt.Fprintf(stderr, "beak build: unknown flag %s\n%s", a, buildUsage)
				return exitUsage
			}
			paths = append(paths, a)
		}
	}
	if len(paths) == 0 {
		paths = []string{"src"}
	}
	all, mine, errs, code := checkedProgram("build", paths, false, stdout, stderr)
	if code != exitOK {
		return code
	}
	if errs > 0 {
		fmt.Fprintf(stdout, "beak build: %d error(s); nothing was written\n", errs)
		return exitProblems
	}
	if len(mine) == 0 {
		fmt.Fprintln(stderr, "beak build: nothing to build")
		return exitEnv
	}
	if dumpIR {
		p, err := ir.Lower(mine)
		if err != nil {
			fmt.Fprintf(stderr, "beak build: %v\n", err)
			return exitInternal
		}
		fmt.Fprint(stdout, ir.Dump(p))
		return exitOK
	}

	dir := paths[0]
	if st, err := os.Stat(dir); err == nil && !st.IsDir() {
		dir = filepath.Dir(dir)
	}
	proj := readProject(dir)
	if out == "" {
		out = "dist"
		if proj != nil {
			out = filepath.Join(proj.root, "dist")
		}
	}
	if pkg == "" {
		if proj != nil && proj.name != "" {
			pkg = proj.name
		} else {
			abs, _ := filepath.Abs(dir)
			pkg = filepath.Base(abs)
		}
	}
	pkg = strings.ReplaceAll(strings.ToLower(pkg), "-", "_")

	var targets []string
	switch {
	case target == "all":
		targets = emit.Implemented()
		for _, k := range emit.Known() {
			if _, err := emit.Lookup(k); err != nil {
				fmt.Fprintf(stderr, "beak build: skipping %s: not implemented yet\n", k)
			}
		}
	case target != "":
		targets = []string{target}
	case proj != nil && len(proj.targets) > 0:
		targets = proj.targets
	default:
		targets = emit.Implemented()
	}
	var emitters []emit.Emitter
	for _, t := range targets {
		e, err := emit.Lookup(t)
		if err != nil {
			fmt.Fprintf(stderr, "beak build: %v\n", err)
			return exitUsage
		}
		emitters = append(emitters, e)
	}

	if !noTest {
		var buf bytes.Buffer
		if c := testCmd(paths, &buf, &buf); c != exitOK {
			stdout.Write(buf.Bytes())
			fmt.Fprintln(stdout, "beak build: examples or specs failed; nothing was written")
			return c
		}
	}

	prog, err := ir.Lower(all)
	if err != nil {
		fmt.Fprintf(stderr, "beak build: %v\n", err)
		return exitInternal
	}
	specs := conform.SpecInputs(all, testCases(dir))
	stale := 0
	for _, e := range emitters {
		cfg := emit.Config{Package: pkg, Version: Version, Specs: specs, NoContracts: proj != nil && proj.noContracts}
		files, err := e.Emit(prog, cfg)
		if err != nil {
			fmt.Fprintf(stderr, "beak build: %s: %v\n", e.Target(), err)
			return exitInternal
		}
		files = append(files, e.Runtime(cfg)...)
		tdir := filepath.Join(out, e.Target())
		if check {
			for _, f := range diffFiles(tdir, pkg, files) {
				fmt.Fprintf(stdout, "stale %s\n", filepath.ToSlash(filepath.Join(tdir, f)))
				stale++
			}
			continue
		}
		if err := conform.Write(tdir, files); err != nil {
			fmt.Fprintf(stderr, "beak build: %v\n", err)
			return exitEnv
		}
		for _, f := range extraFiles(tdir, pkg, files) {
			_ = os.Remove(filepath.Join(tdir, filepath.FromSlash(f)))
		}
		fmt.Fprintf(stdout, "%s: %d files in %s\n", e.Target(), len(files), filepath.ToSlash(tdir))
	}
	if stale > 0 {
		fmt.Fprintf(stdout, "beak build --check: %d stale file(s); run beak build\n", stale)
		return exitProblems
	}
	if check {
		fmt.Fprintln(stdout, "beak build --check: dist is up to date")
	}
	return exitOK
}

// diffFiles lists generated files whose content on disk differs or is missing, and files in
// the package directory that beak would remove.
func diffFiles(dir, pkg string, files []emit.File) []string {
	var out []string
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f.Path)))
		if err != nil || !bytes.Equal(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")), f.Data) {
			out = append(out, f.Path)
		}
	}
	out = append(out, extraFiles(dir, pkg, files)...)
	sort.Strings(out)
	return out
}

// extraFiles lists files in the generated package directories (the package, tests/, and every
// directory the build writes to, such as Go's per-module packages) that the build did not
// produce.
func extraFiles(dir, pkg string, files []emit.File) []string {
	want := map[string]bool{}
	subs := []string{pkg, "tests"}
	seen := map[string]bool{pkg: true, "tests": true}
	for _, f := range files {
		want[f.Path] = true
		if d, _, ok := strings.Cut(f.Path, "/"); ok && !seen[d] {
			seen[d] = true
			subs = append(subs, d)
		}
	}
	var out []string
	for _, sub := range subs {
		entries, err := os.ReadDir(filepath.Join(dir, sub))
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			p := sub + "/" + e.Name()
			if !want[p] {
				out = append(out, p)
			}
		}
	}
	return out
}

const conformanceUsage = `Usage: beak conformance [--target python|go] [--dir DIR] [--filter TEXT] [--out DIR] [--verbose]

Build every program of the conformance suite (default dir: testdata/conformance) for the target,
run its examples with the target toolchain and compare each outcome with manifest.txt
(docs/conformance.md). Spec lines compare "pass" or "E603 CAUSE"; targets run the interpreter's
generated cases without shrinking, so the counterexample may differ. Prints the failures and a
summary (--verbose also lists deferred lines, for targets under construction).

Exit codes: 0 every run line matched, 1 a line failed, 2 usage error or a target that is not
implemented yet, 4 the target toolchain is missing or a file cannot be read.
`

func conformanceCmd(args []string, stdout, stderr io.Writer) int {
	target, dir, filter, out := "python", filepath.Join("testdata", "conformance"), "", ""
	verbose := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		val := func() (string, bool) {
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "beak conformance: %s needs a value\n%s", a, conformanceUsage)
				return "", false
			}
			i++
			return args[i], true
		}
		var ok bool
		switch a {
		case "--target", "-target":
			target, ok = val()
		case "--dir", "-dir":
			dir, ok = val()
		case "--filter", "-filter":
			filter, ok = val()
		case "--out", "-out":
			out, ok = val()
		case "--verbose", "-verbose", "-v":
			verbose, ok = true, true
		case "-h", "--help", "-help":
			fmt.Fprint(stdout, conformanceUsage)
			return exitOK
		default:
			fmt.Fprintf(stderr, "beak conformance: unknown argument %s\n%s", a, conformanceUsage)
			return exitUsage
		}
		if !ok {
			return exitUsage
		}
	}
	e, err := emit.Lookup(target)
	if err != nil {
		fmt.Fprintf(stderr, "beak conformance: %v\n", err)
		return exitUsage
	}
	t, ok := e.(conform.Target)
	if !ok {
		fmt.Fprintf(stderr, "beak conformance: target %s cannot run its output yet\n", target)
		return exitUsage
	}
	rep, err := conform.Run(t, conform.Options{Dir: dir, Out: out, Filter: filter, Version: Version})
	if err != nil {
		var nf *os.PathError
		if errors.As(err, &nf) || strings.Contains(err.Error(), "no Python") || strings.Contains(err.Error(), "no Go toolchain") {
			fmt.Fprintf(stderr, "beak conformance: %v\n", err)
			return exitEnv
		}
		fmt.Fprintf(stderr, "beak conformance: %v\n", err)
		return exitProblems
	}
	for _, l := range rep.Failed {
		fmt.Fprintln(stdout, "FAIL "+l)
	}
	if verbose {
		for _, l := range rep.Deferred {
			fmt.Fprintln(stdout, "DEFERRED "+l)
		}
	}
	fmt.Fprintf(stdout, "%s (%s %s): %d passed, %d deferred, %d failed\n", target, target, rep.Toolchain,
		len(rep.Passed), len(rep.Deferred), len(rep.Failed))
	if len(rep.Failed) > 0 {
		return exitProblems
	}
	return exitOK
}
