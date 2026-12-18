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
)

// Version is the toolchain version.
const Version = "0.0.0-m1b"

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
	case "new", "test", "build", "bench", "merge":
		fmt.Fprintf(stderr, "beak %s is not implemented yet (see spec.md section 18 for the milestones)\n", args[0])
		return exitUsage
	}
	fmt.Fprintf(stderr, "beak: unknown command %q\n%s", args[0], usage)
	return exitUsage
}

const usage = `Usage: beak COMMAND [ARGS]

  check [PATH...] [--json] [--dump-ast]   report syntax errors and stale id sidecars
  fmt [PATH...] [--check] [--stdout]      rewrite files in canonical form and sync their ids
  show PATH [--ids] [--node ID]           print the canonical text, or the edit view with ids
  sync [PATH...] [--json]                 re-attach ids after text edits; update .beak/ids
  edit [FILE|-]                           apply a JSON batch of edits by node id
  explain CODE                            explain a diagnostic code
  help [TOPIC]                            help pages
  --version                               print the version
`

const checkUsage = `Usage: beak check [PATH...] [--json] [--dump-ast]

Parse every .beak file in the given files and directories (default: src/) and print diagnostics,
one per line. In this version only syntax is checked (no names, types, effects or contracts
yet), plus, for a file inside a project (a beak.toml above it), that its id sidecar in .beak/ids/
matches the file (E505 corrupt, E501 stale; a missing sidecar is only warning W509: run beak sync).

  --json       print each diagnostic as one JSON object per line
  --dump-ast   print each file's syntax tree (an S-expression) before its diagnostics

Exit codes: 0 no errors, 1 errors found, 2 usage error, 4 a file or directory cannot be read,
5 internal error.
`

func check(args []string, stdout, stderr io.Writer) int {
	var paths []string
	jsonOut, dump := false, false
	for _, a := range args {
		switch a {
		case "--json", "-json":
			jsonOut = true
		case "--dump-ast", "-dump-ast":
			dump = true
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
	errors, warnings, internal, truncated := 0, 0, false, 0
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
		for _, d := range dl.Items {
			if jsonOut {
				fmt.Fprintln(stdout, d.JSON())
			} else {
				fmt.Fprintln(stdout, d.Text())
			}
			if d.Code == "E901" {
				internal = true
			}
		}
		errors += dl.Errors()
		if dl.Errors() == 0 {
			if d := sidecarCheck(name, tree, string(src)); d != nil {
				if jsonOut {
					fmt.Fprintln(stdout, d.JSON())
				} else {
					fmt.Fprintln(stdout, d.Text())
				}
				if d.IsWarning() {
					warnings++
				} else {
					errors++
				}
			}
		}
		if dl.Truncated {
			truncated++
			fmt.Fprintf(stderr, "beak check: %s: stopped after %d errors\n", name, diag.MaxErrors)
		}
	}
	if !jsonOut {
		w := ""
		if warnings > 0 {
			w = fmt.Sprintf(", %d warning(s)", warnings)
		}
		fmt.Fprintf(stderr, "beak check: %d file(s), %d error(s)%s (syntax only)\n", len(files), errors, w)
	}
	switch {
	case internal:
		return exitInternal
	case errors > 0:
		return exitProblems
	}
	return exitOK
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
var implemented = map[string]bool{"M1a": true, "M1b": true}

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
