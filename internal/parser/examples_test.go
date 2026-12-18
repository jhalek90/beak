package parser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestExamplesParse fails if any file in examples/ has a syntax error.
func TestExamplesParse(t *testing.T) {
	files, err := filepath.Glob("../../examples/*.beak")
	if err != nil || len(files) == 0 {
		t.Fatalf("no examples found: %v", err)
	}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		_, dl := ParseFile(filepath.Base(f), string(src))
		for _, d := range dl.Items {
			t.Errorf("%s", d.Text())
		}
	}
}

// countNotes counts note lines in source (outside strings is good enough for the examples).
func countNotes(src string) int {
	n := 0
	for _, line := range strings.Split(src, "\n") {
		if strings.Contains(line, "--") {
			n++
		}
	}
	return n
}
