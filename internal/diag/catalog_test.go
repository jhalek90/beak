package diag

import (
	"flag"
	"os"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite docs/errors.md")

var rangeNames = map[byte]string{'1': "E1xx: syntax and lexing", '2': "E2xx: names and types",
	'3': "E3xx: effects", '4': "E4xx: contracts", '5': "E5xx: ids and edits",
	'6': "E6xx: tests and traps", '7': "E7xx: build and emitters", '8': "E8xx: project",
	'9': "E9xx: internal"}

// Catalog gives docs/errors.md: every code with its title, the milestone that checks it, the
// explanation and the wrong and right examples, generated from the code table so it cannot drift.
func Catalog() string {
	var b strings.Builder
	b.WriteString("# Beak error catalog\n\n")
	b.WriteString("Generated from `internal/diag` by `go test ./internal/diag -update`; do not edit by hand.\n")
	b.WriteString("`beak explain CODE` prints the same text. Codes starting with W are warnings and never change\n")
	b.WriteString("the exit code. Ranges and the JSON form: spec.md section 13.\n\n")
	b.WriteString("| code | title | checked from |\n|---|---|---|\n")
	all := All()
	for _, in := range all {
		b.WriteString("| [" + in.Code + "](#" + strings.ToLower(in.Code) + ") | " + strings.ReplaceAll(in.Title, "|", "\\|") + " | " + in.Checked + " |\n")
	}
	var cur byte
	for _, in := range all {
		if r := in.Code[1]; r != cur {
			cur = r
			b.WriteString("\n## " + rangeNames[r] + "\n")
		}
		b.WriteString("\n### " + in.Code + "\n\n**" + in.Title + "** (checked from " + in.Checked + ")\n\n")
		b.WriteString(in.Explain + "\n\nWrong:\n\n```\n" + in.Wrong + "\n```\n\nRight:\n\n```\n" + in.Right + "\n```\n")
	}
	return b.String()
}

func TestErrorsDoc(t *testing.T) {
	const path = "../../docs/errors.md"
	got := Catalog()
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil || strings.ReplaceAll(string(want), "\r\n", "\n") != got {
		t.Errorf("docs/errors.md is out of date: run go test ./internal/diag -update")
	}
}
