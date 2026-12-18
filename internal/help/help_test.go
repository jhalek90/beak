package help

import (
	"os"
	"strings"
	"testing"
)

// TestCheatsheetInSync fails when the embedded cheat sheet differs from docs/cheatsheet.md.
// Fix it by copying docs/cheatsheet.md to internal/help/topics/cheatsheet.md.
func TestCheatsheetInSync(t *testing.T) {
	want, err := os.ReadFile("../../docs/cheatsheet.md")
	if err != nil {
		t.Fatal(err)
	}
	got, ok := Topic("cheatsheet")
	if !ok {
		t.Fatal("no cheatsheet topic")
	}
	norm := func(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }
	if norm(got) != norm(string(want)) {
		t.Error("internal/help/topics/cheatsheet.md differs from docs/cheatsheet.md: copy it over")
	}
}

func TestTopics(t *testing.T) {
	want := []string{"cheatsheet", "commands", "contracts", "edit", "effects", "errors", "examples", "syntax", "tasks", "types"}
	if got := strings.Join(Topics(), " "); got != strings.Join(want, " ") {
		t.Errorf("topics: %s", got)
	}
}
