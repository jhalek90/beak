package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/jhalek90/beak/internal/edit"
	"github.com/jhalek90/beak/internal/ids"
	"github.com/jhalek90/beak/internal/types"
)

const editUsage = `Usage: beak edit [FILE|-]

Apply one edit batch (spec.md section 5.4, docs/edit-protocol.md), read from FILE or from
standard input. The batch names a source file relative to the project root (the directory with
beak.toml at or above the current directory), the checksum the agent read (the sum in the
header of beak show --ids) and a list of ops by node id: replace, insert_before, insert_after,
delete (append, move and rename come in M7). Text is Beak source at indentation 0.

The batch is atomic: on a stale checksum (E501), an unknown id (E502), a result that does not
parse (E504) or ops that overlap (E506) nothing is written, the diagnostic is printed as JSON
and the exit code is 3. Otherwise the file is rewritten in canonical form, its sidecar updated
(every node the batch did not touch keeps its id; a replaced node keeps its id) and the reply
is printed as JSON: {"file","sum","new_ids":{"<op index>":[ids]},"lost":[ids]}, followed by the
edited file's name and type diagnostics as JSON lines (they do not undo the edit).

Exit codes: 0 applied and clean, 1 applied with errors in the result, 2 malformed batch or usage
error, 3 rejected, 4 a file cannot be read
or written or no beak.toml was found.
`

func editCmd(args []string, stdout, stderr io.Writer, stdin io.Reader) int {
	src := "-"
	for _, a := range args {
		switch {
		case a == "-h" || a == "--help" || a == "-help":
			fmt.Fprint(stdout, editUsage)
			return exitOK
		case a == "-":
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(stderr, "beak edit: unknown flag %s\n%s", a, editUsage)
			return exitUsage
		}
	}
	if len(args) > 1 {
		fmt.Fprint(stderr, editUsage)
		return exitUsage
	}
	if len(args) == 1 {
		src = args[0]
	}
	var data []byte
	var err error
	if src == "-" {
		data, err = io.ReadAll(stdin)
	} else {
		data, err = os.ReadFile(src)
	}
	if err != nil {
		fmt.Fprintf(stderr, "beak edit: %v\n", err)
		return exitEnv
	}
	batch, err := edit.ParseBatch(data)
	if err != nil {
		fmt.Fprintf(stderr, "beak edit: %v\n", err)
		return exitUsage
	}
	root, err := ids.FindRoot(".")
	if err != nil {
		fmt.Fprintf(stderr, "beak edit: %v\n", err)
		return exitEnv
	}
	path := filepath.Join(root, filepath.FromSlash(batch.File))
	proj, err := ids.Locate(path)
	if err != nil {
		fmt.Fprintf(stderr, "beak edit: %v\n", err)
		return exitEnv
	}
	f, err := load(path)
	if err != nil {
		fmt.Fprintf(stderr, "beak edit: %v\n", err)
		return exitEnv
	}
	if f.res == nil {
		d := fileDiag("E504", proj.Rel, "the file has syntax errors; fix them (beak check) before editing by id")
		fmt.Fprintln(stdout, d.JSON())
		return exitRejected
	}
	if _, d := attachIDs(f, proj); d != nil {
		fmt.Fprintln(stdout, d.JSON())
		return exitRejected
	}
	sc, err := proj.Load()
	if err != nil {
		fmt.Fprintf(stderr, "beak edit: %v\n", err)
		return exitEnv
	}
	res, d := edit.Apply(proj.Rel, f.src, sc, batch)
	if d != nil {
		fmt.Fprintln(stdout, d.JSON())
		return exitRejected
	}
	if err := os.WriteFile(path, []byte(res.Text), 0o644); err != nil {
		fmt.Fprintf(stderr, "beak edit: %v\n", err)
		return exitEnv
	}
	if _, err := proj.Save(res.Sidecar); err != nil {
		fmt.Fprintf(stderr, "beak edit: %v\n", err)
		return exitEnv
	}
	b, _ := json.Marshal(edit.Reply{File: proj.Rel, Sum: res.Sum, NewIDs: res.NewIDs, Lost: res.Lost})
	fmt.Fprintln(stdout, string(b))
	if editedDiags(path, proj, stdout) {
		return exitProblems
	}
	return exitOK
}

// editedDiags type-checks the edited file and prints its diagnostics as JSON lines (spec.md
// section 5.4: they follow the reply and do not undo the edit). It reports whether there were
// errors.
func editedDiags(path string, proj *ids.Project, stdout io.Writer) bool {
	f, err := load(path)
	if err != nil || f.res == nil {
		return false
	}
	nodes, d := attachIDs(f, proj)
	if d != nil {
		return false
	}
	types.SetIDs(nodes)
	tf := &types.File{Name: proj.Rel, Src: f.src, AST: f.tree, Sum: ids.Sum(f.res.Text)}
	for _, info := range types.Check(addUsedFrom(path, tf)) {
		if info.File != tf {
			continue
		}
		for _, d := range info.Diags.Items {
			fmt.Fprintln(stdout, d.JSON())
		}
		return info.Diags.Errors() > 0
	}
	return false
}

// addUsedFrom adds the modules used by tf, read from the directory of path.
func addUsedFrom(path string, tf *types.File) []*types.File {
	probe := &types.File{Name: filepath.ToSlash(path), AST: tf.AST}
	all := addUsed([]*types.File{probe})
	all[0] = tf
	return all
}
