package parser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jhalek90/beak/internal/diag"
	"github.com/jhalek90/beak/internal/lexer"
)

// benchInput is the biggest example with its definitions repeated 200 times after one module
// header (about 400 KB): a syntactically valid file.
func benchInput(b *testing.B) string {
	files, _ := filepath.Glob("../../examples/*.beak")
	var biggest string
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err == nil && len(src) > len(biggest) {
			biggest = string(src)
		}
	}
	if biggest == "" {
		b.Fatal("no examples")
	}
	biggest = strings.ReplaceAll(biggest, "\r\n", "\n")
	head, body := biggest, ""
	if i := strings.Index(biggest, "\n\n"); i >= 0 {
		head, body = biggest[:i+2], biggest[i+2:]
	}
	var sb strings.Builder
	sb.WriteString(head)
	for i := 0; i < 200; i++ {
		sb.WriteString(body)
		sb.WriteString("\n")
	}
	return sb.String()
}

func BenchmarkLexer(b *testing.B) {
	src := benchInput(b)
	b.SetBytes(int64(len(src)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var dl diag.List
		lexer.Lex(src, &dl)
	}
}

func BenchmarkParser(b *testing.B) {
	src := benchInput(b)
	if _, dl := ParseFile("bench.beak", src); len(dl.Items) > 0 {
		b.Fatalf("bench input has errors: %s", dl.Items[0].Text())
	}
	b.SetBytes(int64(len(src)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ParseFile("bench.beak", src)
	}
}
