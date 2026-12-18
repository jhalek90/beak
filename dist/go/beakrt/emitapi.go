package beakrt

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

// Helpers the emitter's generated code calls directly (docs/go-target.md).

// Is reports whether v holds the case struct C (a pattern or `x is Case` on a generated enum).
func Is[C any](v any) bool {
	_, ok := v.(C)
	return ok
}

// CaseName gives the name of an enum value's case (`x.name`).
func CaseName(c Case) string {
	n, _ := c.BeakCase()
	return n
}

// ListIn is `x in xs`: membership by Beak equality. x is evaluated before xs.
func ListIn[T any](x T, xs []T) bool {
	for _, y := range xs {
		if Eq(x, y) {
			return true
		}
	}
	return false
}

// MapIn is `k in m`: key membership.
func MapIn[K, V any](k K, m Map[K, V]) bool { return m.Has(k) }

// StrIn is `part in s`: substring test.
func StrIn(part, s string) bool { return strings.Contains(s, part) }

// Func is a function a program can call from the command line (go run . MODULE FUNCTION JSON...):
// Call decodes each argument from JSON into its parameter's type and calls it.
type Func struct {
	Params int
	Call   func(args []string) any
}

// CallMain runs `MODULE FUNCTION JSON...` with the real effects and prints the result's text
// form. It gives the process exit code.
func CallMain(funcs map[string]map[string]Func, args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: MODULE FUNCTION [JSON...]")
		return 2
	}
	mod, ok := funcs[args[0]]
	if !ok {
		var names []string
		for k := range funcs {
			names = append(names, k)
		}
		sort.Strings(names)
		fmt.Fprintf(os.Stderr, "unknown module %s (modules: %s)\n", args[0], strings.Join(names, ", "))
		return 2
	}
	f, ok := mod[args[1]]
	if !ok {
		fmt.Fprintf(os.Stderr, "unknown function %s in %s\n", args[1], args[0])
		return 2
	}
	if len(args)-2 != f.Params {
		fmt.Fprintf(os.Stderr, "%s takes %d argument(s), got %d\n", args[1], f.Params, len(args)-2)
		return 2
	}
	return RunMain(func() any { return f.Call(args[2:]) })
}

// Report appends one test result as a JSON line to the file named by $BEAK_REPORT, if set (beak
// test --target go reads it).
func Report(file string, tc Test, outcome, detail string) {
	path := os.Getenv("BEAK_REPORT")
	if path == "" {
		return
	}
	rec := map[string]string{"kind": tc.Kind, "file": file, "name": tc.Name, "outcome": outcome, "detail": detail}
	data, _ := json.Marshal(rec)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(data, '\n'))
}
