package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/diag"
	"github.com/jhalek90/beak/internal/format"
	"github.com/jhalek90/beak/internal/ids"
	"github.com/jhalek90/beak/internal/types"
)

// exitRejected is exit code 3 (an edit or merge was rejected); show uses 2 for an unknown id.
const exitRejected = 3

const fmtUsage = `Usage: beak fmt [PATH...] [--check] [--stdout] [--json]

Rewrite every .beak file in the given files and directories (default: src/) in the canonical
format (docs/format.md), then, for a file inside a project (a beak.toml above it), re-attach its
node ids and update its sidecar in .beak/ids/ (as beak sync does). A file with syntax errors is
left alone and its errors are printed.

  --check    write nothing; list the files that are not canonical and exit 1 if there are any
  --stdout   write nothing; print the formatted text of each file
  --json     print diagnostics as JSON lines

Exit codes: 0 ok, 1 syntax errors or (with --check) a file is not canonical, 2 usage error,
4 a file cannot be read or written.
`

const showUsage = `Usage: beak show PATH [--ids] [--node ID] [--effects] [--json]

Print the file in canonical form. With --ids print the edit view instead: a header line
"-- <file> sum <checksum>" and the canonical text with " #id" at the end of the first line of
every node that has an id. --node ID prints only that node and its children, as in the edit
view. Ids come from the sidecar in .beak/ids/; when the file changed since the last sync the
ids are stale (E501) and nothing is printed: run beak sync first.

--effects prints the effects instead (docs/effects.md): a first line "-- <file> effects", then
"module NAME inferred EFFECTS" with the needs line, and one line per function, "fn NAME
DECLARED", followed by "used USED" when the body uses fewer or other effects than it declares
and "blocking" when it has a blocking effect (task, http, db, fs). --json prints one JSON object
instead. The file is type-checked for this; with errors it exits 1 (run beak check).

Exit codes: 0 ok, 1 syntax errors (or type errors with --effects), a missing or stale sidecar, 2 usage error or unknown id
(E502), 4 a file cannot be read or no beak.toml was found.
`

const syncUsage = `Usage: beak sync [PATH...] [--json]

Re-attach node ids after the text of a file was edited directly, and update its sidecar in
.beak/ids/ (default: every .beak file under src/). Each node keeps the id of the node it
matches; new nodes get fresh ids; ids of nodes that are gone are retired, never reused, and
reported as W508. Prints a report per file: the ids that moved or were re-attached to an
edited node, the new ids and the lost ids (with --json one JSON object per file).

Exit codes: 0 ok, 1 syntax errors or a corrupt sidecar (E505), 2 usage error, 4 a file cannot
be read or written or no beak.toml was found.
`

type flags struct {
	set   map[string]bool
	node  string
	paths []string
}

// parseFlags reads boolean flags (given without dashes in allowed) and --node VALUE.
func parseFlags(cmd string, args []string, allowed []string, usage string, stdout, stderr io.Writer) (*flags, int, bool) {
	f := &flags{set: map[string]bool{}}
	ok := map[string]bool{}
	for _, a := range allowed {
		ok[a] = true
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "-h" || a == "--help" || a == "-help" {
			fmt.Fprint(stdout, usage)
			return nil, exitOK, false
		}
		if !strings.HasPrefix(a, "-") {
			f.paths = append(f.paths, a)
			continue
		}
		name := strings.TrimLeft(a, "-")
		if name == "node" && ok["node"] {
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "beak %s: --node needs an id\n", cmd)
				return nil, exitUsage, false
			}
			i++
			f.node = strings.TrimPrefix(args[i], "#")
			continue
		}
		if !ok[name] || name == "node" {
			fmt.Fprintf(stderr, "beak %s: unknown flag %s\n%s", cmd, a, usage)
			return nil, exitUsage, false
		}
		f.set[name] = true
	}
	return f, 0, true
}

// fileDiag builds a file-level diagnostic (line 1, column 1).
func fileDiag(code, file, msg string) diag.Diagnostic {
	return diag.Diagnostic{Code: code, File: file, Pos: diag.Pos{Line: 1, Col: 1}, Msg: msg}
}

func printDiag(w io.Writer, d diag.Diagnostic, jsonOut bool) {
	if jsonOut {
		fmt.Fprintln(w, d.JSON())
	} else {
		fmt.Fprintln(w, d.Text())
	}
}

// loaded is a parsed and formatted source file.
type loaded struct {
	name string // the path as given, forward slashes
	src  string
	tree *ast.File
	res  *format.Result
	dl   *diag.List
}

func load(path string) (*loaded, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	name := filepath.ToSlash(filepath.Clean(path))
	res, tree, dl := format.Source(name, string(src))
	return &loaded{name: name, src: string(src), tree: tree, res: res, dl: dl}, nil
}

func fmtCmd(args []string, stdout, stderr io.Writer) int {
	fl, code, ok := parseFlags("fmt", args, []string{"check", "stdout", "json"}, fmtUsage, stdout, stderr)
	if !ok {
		return code
	}
	files, code := sourceFiles("fmt", fl.paths, stderr)
	if code != exitOK {
		return code
	}
	jsonOut := fl.set["json"]
	problems := 0
	for _, path := range files {
		f, err := load(path)
		if err != nil {
			fmt.Fprintf(stderr, "beak fmt: %v\n", err)
			return exitEnv
		}
		if f.res == nil {
			for _, d := range f.dl.Items {
				printDiag(stdout, d, jsonOut)
			}
			problems++
			continue
		}
		canonical := format.IsCanonical(f.src, f.res.Text)
		switch {
		case fl.set["stdout"]:
			fmt.Fprint(stdout, f.res.Text)
			continue
		case fl.set["check"]:
			if !canonical {
				fmt.Fprintln(stdout, f.name)
				problems++
			}
			continue
		}
		if !canonical {
			if err := os.WriteFile(path, []byte(f.res.Text), 0o644); err != nil {
				fmt.Fprintf(stderr, "beak fmt: %v\n", err)
				return exitEnv
			}
			fmt.Fprintf(stderr, "formatted %s\n", f.name)
		}
		proj, err := ids.Locate(path)
		if errors.Is(err, ids.ErrNoProject) {
			continue // a file outside a project has no sidecar
		}
		if err != nil {
			fmt.Fprintf(stderr, "beak fmt: %v\n", err)
			return exitEnv
		}
		rep, d, err := syncFile(f, proj)
		if err != nil {
			fmt.Fprintf(stderr, "beak fmt: %v\n", err)
			return exitEnv
		}
		if d != nil {
			printDiag(stdout, *d, jsonOut)
			problems++
			continue
		}
		if rep.Changed() {
			fmt.Fprintf(stderr, "synced %s: %d re-attached, %d new, %d lost\n", proj.Rel, len(rep.Matched), len(rep.New), len(rep.Lost))
		}
		for _, e := range rep.Lost {
			printDiag(stdout, lostDiag(proj.Rel, e), jsonOut)
		}
	}
	if problems > 0 {
		return exitProblems
	}
	return exitOK
}

// sourceFiles expands the paths (default src) to .beak files.
func sourceFiles(cmd string, paths []string, stderr io.Writer) ([]string, int) {
	if len(paths) == 0 {
		paths = []string{"src"}
	}
	files, err := collect(paths)
	if err != nil {
		fmt.Fprintf(stderr, "beak %s: %v\n", cmd, err)
		return nil, exitEnv
	}
	if len(files) == 0 {
		fmt.Fprintf(stderr, "beak %s: no .beak files in %s\n", cmd, strings.Join(paths, " "))
		return nil, exitEnv
	}
	return files, exitOK
}

// syncFile reconciles a formatted file's ids with its sidecar and saves the sidecar. A corrupt
// sidecar gives an E505 diagnostic and changes nothing.
func syncFile(f *loaded, proj *ids.Project) (*ids.Report, *diag.Diagnostic, error) {
	old, err := proj.Load()
	var pe *ids.ParseError
	if errors.As(err, &pe) {
		d := fileDiag("E505", proj.Rel, "corrupt id sidecar "+sidecarName(proj)+": "+pe.Error()+" (delete it to start over with fresh ids)")
		return nil, &d, nil
	}
	if err != nil {
		return nil, nil, err
	}
	nodes := ids.Collect(f.tree, f.res)
	s, rep := ids.Reconcile(old, nodes, ids.Sum(f.res.Text))
	if _, err := proj.Save(s); err != nil {
		return nil, nil, err
	}
	return rep, nil, nil
}

func sidecarName(p *ids.Project) string {
	return ".beak/ids/" + p.Rel + ".ids"
}

func lostDiag(file string, e ids.Entry) diag.Diagnostic {
	d := fileDiag("W508", file, "id lost in sync: "+describe(e)+" (was at "+e.OldPath+"); it is retired and never reused")
	d.ID = e.ID
	return d
}

func describe(e ids.Entry) string {
	if e.Name != "" {
		return e.Kind + " " + e.Name
	}
	return e.Kind
}

func syncCmd(args []string, stdout, stderr io.Writer) int {
	fl, code, ok := parseFlags("sync", args, []string{"json"}, syncUsage, stdout, stderr)
	if !ok {
		return code
	}
	files, code := sourceFiles("sync", fl.paths, stderr)
	if code != exitOK {
		return code
	}
	jsonOut := fl.set["json"]
	problems := 0
	for _, path := range files {
		proj, err := ids.Locate(path)
		if err != nil {
			fmt.Fprintf(stderr, "beak sync: %s: %v\n", path, err)
			return exitEnv
		}
		f, err := load(path)
		if err != nil {
			fmt.Fprintf(stderr, "beak sync: %v\n", err)
			return exitEnv
		}
		if f.res == nil {
			for _, d := range f.dl.Items {
				printDiag(stdout, d, jsonOut)
			}
			problems++
			continue
		}
		rep, d, err := syncFile(f, proj)
		if err != nil {
			fmt.Fprintf(stderr, "beak sync: %v\n", err)
			return exitEnv
		}
		if d != nil {
			printDiag(stdout, *d, jsonOut)
			problems++
			continue
		}
		sum := ids.Sum(f.res.Text)
		if jsonOut {
			printReportJSON(stdout, proj.Rel, sum, rep)
			continue
		}
		printReport(stdout, proj.Rel, sum, rep)
	}
	if problems > 0 {
		return exitProblems
	}
	return exitOK
}

func printReport(w io.Writer, file, sum string, rep *ids.Report) {
	total := rep.Same + len(rep.Matched) + len(rep.New)
	if rep.First {
		fmt.Fprintf(w, "%s sum %s: %d ids, first sync (beak show --ids lists them)\n", file, sum, total)
		return
	}
	fmt.Fprintf(w, "%s sum %s: %d ids: %d unchanged, %d re-attached, %d new, %d lost\n",
		file, sum, total, rep.Same, len(rep.Matched), len(rep.New), len(rep.Lost))
	for _, e := range rep.Matched {
		fmt.Fprintf(w, "  %s #%s %s %s -> %s\n", e.How, e.ID, describe(e), e.OldPath, e.Path)
	}
	for _, e := range rep.New {
		fmt.Fprintf(w, "  new #%s %s %s (line %d)\n", e.ID, describe(e), e.Path, e.Line)
	}
	for _, e := range rep.Lost {
		fmt.Fprintln(w, lostDiag(file, e).Text())
	}
}

func printReportJSON(w io.Writer, file, sum string, rep *ids.Report) {
	type lost struct {
		ids.Entry
		Code string `json:"code"`
	}
	out := struct {
		File    string      `json:"file"`
		Sum     string      `json:"sum"`
		First   bool        `json:"first"`
		Same    int         `json:"unchanged"`
		Matched []ids.Entry `json:"reattached"`
		New     []ids.Entry `json:"new"`
		Lost    []lost      `json:"lost"`
	}{File: file, Sum: sum, First: rep.First, Same: rep.Same, Matched: rep.Matched, New: rep.New, Lost: []lost{}}
	if out.Matched == nil {
		out.Matched = []ids.Entry{}
	}
	if out.New == nil {
		out.New = []ids.Entry{}
	}
	for _, e := range rep.Lost {
		out.Lost = append(out.Lost, lost{e, "W508"})
	}
	b, _ := json.Marshal(out)
	fmt.Fprintln(w, string(b))
}

func showCmd(args []string, stdout, stderr io.Writer) int {
	fl, code, ok := parseFlags("show", args, []string{"ids", "node", "json", "effects"}, showUsage, stdout, stderr)
	if !ok {
		return code
	}
	if len(fl.paths) != 1 {
		fmt.Fprint(stderr, showUsage)
		return exitUsage
	}
	jsonOut := fl.set["json"]
	f, err := load(fl.paths[0])
	if err != nil {
		fmt.Fprintf(stderr, "beak show: %v\n", err)
		return exitEnv
	}
	if f.res == nil {
		for _, d := range f.dl.Items {
			printDiag(stdout, d, jsonOut)
		}
		return exitProblems
	}
	if fl.set["effects"] {
		return showEffects(f, jsonOut, stdout, stderr)
	}
	if !fl.set["ids"] && fl.node == "" {
		fmt.Fprint(stdout, f.res.Text)
		return exitOK
	}
	proj, err := ids.Locate(fl.paths[0])
	if err != nil {
		fmt.Fprintf(stderr, "beak show: %s: %v\n", fl.paths[0], err)
		return exitEnv
	}
	nodes, d := attachIDs(f, proj)
	if d != nil {
		printDiag(stdout, *d, jsonOut)
		return exitProblems
	}
	sum := ids.Sum(f.res.Text)
	if fl.node != "" {
		text, found := ids.NodeView(proj.Rel, sum, f.res, nodes, fl.node)
		if !found {
			d := fileDiag("E502", proj.Rel, "unknown id #"+fl.node+" (beak show --ids lists the ids)")
			printDiag(stdout, d, jsonOut)
			return exitUsage
		}
		fmt.Fprint(stdout, text)
		return exitOK
	}
	fmt.Fprint(stdout, ids.EditView(proj.Rel, sum, f.res, nodes))
	return exitOK
}

// attachIDs gives the file's nodes their ids from a sidecar that matches the file; otherwise it
// gives the diagnostic: E505 when the sidecar is missing or corrupt, E501 when it is stale.
func attachIDs(f *loaded, proj *ids.Project) ([]*ids.Node, *diag.Diagnostic) {
	sc, err := proj.Load()
	if err != nil {
		d := fileDiag("E505", proj.Rel, "cannot read id sidecar "+sidecarName(proj)+": "+err.Error())
		return nil, &d
	}
	if sc == nil {
		d := fileDiag("E505", proj.Rel, "no id sidecar "+sidecarName(proj)+": run beak sync")
		return nil, &d
	}
	sum := ids.Sum(f.res.Text)
	if sc.Sum != sum {
		d := fileDiag("E501", proj.Rel, "stale ids: the file changed since its last sync (sidecar sum "+sc.Sum+"): run beak sync")
		d.Expected, d.Got = sum, sc.Sum
		return nil, &d
	}
	nodes := ids.Collect(f.tree, f.res)
	if err := ids.Attach(sc, nodes); err != nil {
		d := fileDiag("E505", proj.Rel, "corrupt id sidecar "+sidecarName(proj)+": "+err.Error())
		return nil, &d
	}
	return nodes, nil
}

// sidecarCheck is beak check's sidecar test for a file inside a project: nil when there is no
// project or the sidecar matches. A missing sidecar is only a warning (W509), so a new file
// passes beak check before its first sync; a corrupt (E505) or stale (E501) one is an error.
// When the sidecar matches, the tree's nodes get their ids (for diagnostics and fixes) and the
// file's checksum is returned.
func sidecarCheck(name string, tree *ast.File, src string) (*diag.Diagnostic, string) {
	proj, err := ids.Locate(name)
	if err != nil {
		return nil, ""
	}
	if sc, err := proj.Load(); err == nil && sc == nil {
		d := fileDiag("W509", proj.Rel, "no id sidecar "+sidecarName(proj)+" yet: run beak sync")
		return &d, ""
	}
	f := &loaded{name: name, src: src, tree: tree, res: format.File(tree)}
	nodes, d := attachIDs(f, proj)
	if d != nil {
		return d, ""
	}
	types.SetIDs(nodes)
	return nil, ids.Sum(f.res.Text)
}

// showEffects prints the declared and used effects of each function and the module's inferred
// effects (beak show --effects).
func showEffects(f *loaded, jsonOut bool, stdout, stderr io.Writer) int {
	if e := types.PreludeProblem(); e != "" {
		fmt.Fprintf(stderr, "beak show: internal error in the prelude: %s\n", e)
		return exitInternal
	}
	tf := &types.File{Name: f.name, Src: f.src, AST: f.tree}
	info := types.Check(addUsed([]*types.File{tf}))[0]
	me := types.EffectsOf(info)
	if me == nil {
		fmt.Fprintf(stderr, "beak show: %s has no module header\n", f.name)
		return exitProblems
	}
	if jsonOut {
		var b strings.Builder
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(struct {
			File string `json:"file"`
			*types.ModuleEffects
		}{f.name, me})
		fmt.Fprint(stdout, b.String())
	} else {
		fmt.Fprintln(stdout, "-- "+f.name+" effects")
		fmt.Fprint(stdout, me.Text())
	}
	if n := info.Diags.Errors(); n > 0 {
		fmt.Fprintf(stderr, "beak show: %s has %d error(s); the effects of functions with errors are incomplete (run beak check)\n", f.name, n)
		return exitProblems
	}
	return exitOK
}
