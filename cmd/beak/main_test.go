package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func runBeak(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestExitCodes(t *testing.T) {
	cases := []struct {
		args []string
		code int
	}{
		{[]string{"check", "../../examples"}, exitOK},
		{[]string{"check", "../../testdata/parser/invalid/syntax.beak"}, exitProblems},
		{[]string{"check", "../../no/such/dir"}, exitEnv},
		{[]string{"check", "--bogus"}, exitUsage},
		{[]string{"frobnicate"}, exitUsage},
		{[]string{"fmt", "../../no/such/dir"}, exitEnv},
		{[]string{"fmt", "--check", "../../examples"}, exitOK},
		{[]string{"fmt", "--bogus"}, exitUsage},
		{[]string{"show"}, exitUsage},
		{[]string{"show", "../../examples/plan.beak"}, exitOK},
		{[]string{"show", "--effects", "../../examples/plan.beak"}, exitUsage},
		{[]string{"show", "--ids", "../../examples/plan.beak"}, exitEnv},
		{[]string{"sync", "../../examples/plan.beak"}, exitEnv},
		{[]string{"edit", "--bogus"}, exitUsage},
		{[]string{"explain", "E501"}, exitOK},
		{[]string{"explain", "E107"}, exitOK},
		{[]string{"explain", "E999"}, exitUsage},
		{[]string{"help"}, exitOK},
		{[]string{"help", "cheatsheet"}, exitOK},
		{[]string{"help", "nope"}, exitUsage},
		{[]string{"--version"}, exitOK},
	}
	for _, c := range cases {
		if code, _, stderr := runBeak(c.args...); code != c.code {
			t.Errorf("beak %s: exit %d, want %d (%s)", strings.Join(c.args, " "), code, c.code, stderr)
		}
	}
}

func TestCheckJSON(t *testing.T) {
	code, out, _ := runBeak("check", "--json", "../../testdata/parser/invalid/tokens.beak")
	if code != exitProblems {
		t.Fatalf("exit %d", code)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) < 5 {
		t.Fatalf("want several diagnostics, got %d", len(lines))
	}
	for _, l := range lines {
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("not JSON: %s", l)
		}
		for _, k := range []string{"code", "file", "at", "msg"} {
			if _, ok := m[k]; !ok {
				t.Errorf("missing %q in %s", k, l)
			}
		}
	}
}

func TestDumpAST(t *testing.T) {
	code, out, _ := runBeak("check", "--dump-ast", "../../examples/retry.beak")
	if code != exitOK || !strings.HasPrefix(out, "(file\n  (module retry") {
		t.Errorf("exit %d, output starts %q", code, out[:min(40, len(out))])
	}
}

func TestEveryE1xxHasAnExample(t *testing.T) {
	for _, c := range []string{"E101", "E102", "E103", "E104", "E105", "E106", "E107", "E108", "E109"} {
		_, out, _ := runBeak("explain", c)
		if !strings.Contains(out, "Wrong:") || !strings.Contains(out, "Right:") {
			t.Errorf("beak explain %s has no example:\n%s", c, out)
		}
	}
}
