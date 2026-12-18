package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jhalek90/beak/internal/emit/golang"
	"github.com/jhalek90/beak/internal/emit/python"
)

func TestTestCommand(t *testing.T) {
	code, out, _ := runBeak("test", "../../examples")
	if code != exitOK || !strings.Contains(out, "ok   ../../examples/retry.beak: 3 example(s), 1 spec(s), 0 failed") {
		t.Fatalf("beak test examples: exit %d\n%s", code, out)
	}
	dir := t.TempDir()
	bad := filepath.Join(dir, "calc.beak")
	src := "module calc\n  intent \"t\"\n\nfn add(a:Int,b:Int)->Int\n  intent \"Add\"\n  a+b\n\nexample \"wrong\"\n  expect add(1,2)==4\n\nspec \"commutes\"\n  forall a:Int{0..9},b:Int{0..9}\n  expect add(a,b)==add(b,a)\n"
	if err := os.WriteFile(bad, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ = runBeak("test", bad)
	if code != exitProblems || !strings.Contains(out, "E601") || !strings.Contains(out, "expected 4, got 3") {
		t.Fatalf("failing example: exit %d\n%s", code, out)
	}
	code, out, _ = runBeak("test", "--json", "--filter", "commutes", "--cases", "7", bad)
	var res testResultJSON
	if code != exitOK || json.Unmarshal([]byte(strings.TrimSpace(out)), &res) != nil || !res.Pass || res.Cases != 7 {
		t.Fatalf("filtered json run: exit %d\n%s", code, out)
	}
	for _, args := range [][]string{{"test", "--bogus"}, {"test", "--seed"}, {"test", "--cases", "x"}, {"run"}} {
		if code, _, _ := runBeak(args...); code != exitUsage {
			t.Errorf("%v: exit %d, want %d", args, code, exitUsage)
		}
	}
	if code, _, _ := runBeak("test", "../../no/such/dir"); code != exitEnv {
		t.Errorf("missing dir: exit %d", code)
	}
	if code, _, _ := runBeak("test", "../../testdata/parser/invalid/syntax.beak"); code != exitProblems {
		t.Errorf("syntax errors: exit %d", code)
	}
}

func TestRunCommand(t *testing.T) {
	code, out, _ := runBeak("run", "../../examples/retry.beak", "backoff", "Policy{max_attempts:3,base_ms:100,cap_ms:1000}", "3")
	if code != exitOK || out != "400\n" {
		t.Fatalf("beak run: exit %d %q", code, out)
	}
	code, out, _ = runBeak("run", "../../examples/plan.beak", "plan", `{"a":1}`, `{"b":2}`)
	if code != exitOK || out != "[Create(\"a\",1),Delete(\"b\")]\n" {
		t.Fatalf("beak run plan: exit %d %q", code, out)
	}
	code, out, _ = runBeak("run", "../../examples/retry.beak", "nope")
	if code != exitProblems || !strings.Contains(out, "E201") {
		t.Fatalf("unknown function: exit %d %q", code, out)
	}
}

// TestTestTargetPython runs beak test --target python (skipped without Python 3.10+): the
// generated unittest tests of examples/ pass with the interpreter's summary shape, and a failing
// example and spec fail with their codes.
func TestTestTargetPython(t *testing.T) {
	if _, err := (&python.Emitter{}).Toolchain(); err != nil {
		t.Skipf("no Python 3.10+: %v", err)
	}
	code, out, errOut := runBeak("test", "--target", "python", "../../examples")
	if code != exitOK || !strings.Contains(out, "ok   ../../examples/retry.beak: 3 example(s), 1 spec(s), 0 failed") ||
		!strings.Contains(errOut, "12 example(s), 5 spec(s), 0 failed") {
		t.Fatalf("beak test --target python examples: exit %d\n%s%s", code, out, errOut)
	}
	dir := t.TempDir()
	bad := filepath.Join(dir, "calc.beak")
	src := "module calc\n  intent \"t\"\n\nfn add(a:Int,b:Int)->Int\n  intent \"Add\"\n  a+b\n\nexample \"wrong\"\n  expect add(1,2)==4\n\nspec \"small\"\n  forall a:Int{0..9}\n  expect add(a,1)<5\n"
	if err := os.WriteFile(bad, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ = runBeak("test", "--target", "python", bad)
	if code != exitProblems || !strings.Contains(out, "E601 example \"wrong\"") || !strings.Contains(out, "E603 (E601) spec \"small\"") {
		t.Fatalf("failing tests: exit %d\n%s", code, out)
	}
	if code, _, _ := runBeak("test", "--target", "csharp", bad); code != exitUsage {
		t.Errorf("--target csharp: exit %d", code)
	}
}

// TestTestTargetGo runs beak test --target go (skipped without a Go toolchain): the generated go
// tests of examples/ pass, and a failing example and spec fail with their codes.
func TestTestTargetGo(t *testing.T) {
	if _, err := (&golang.Emitter{}).Toolchain(); err != nil {
		t.Skipf("no Go toolchain: %v", err)
	}
	code, out, errOut := runBeak("test", "--target", "go", "../../examples")
	if code != exitOK || !strings.Contains(out, "ok   ../../examples/retry.beak: 3 example(s), 1 spec(s), 0 failed") ||
		!strings.Contains(errOut, "12 example(s), 5 spec(s), 0 failed") {
		t.Fatalf("beak test --target go examples: exit %d\n%s%s", code, out, errOut)
	}
	dir := t.TempDir()
	bad := filepath.Join(dir, "calc.beak")
	src := "module calc\n  intent \"t\"\n\nfn add(a:Int,b:Int)->Int\n  intent \"Add\"\n  a+b\n\nexample \"wrong\"\n  expect add(1,2)==4\n\nspec \"small\"\n  forall a:Int{0..9}\n  expect add(a,1)<5\n"
	if err := os.WriteFile(bad, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ = runBeak("test", "--target", "go", bad)
	if code != exitProblems || !strings.Contains(out, "E601 example \"wrong\"") || !strings.Contains(out, "E603 (E601) spec \"small\"") {
		t.Fatalf("failing tests: exit %d\n%s", code, out)
	}
}
