package beakrt

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
)

// The example and spec runner (docs/semantics.md section 12, docs/conformance.md): every run of
// an example or spec case gets a fresh scheduler and fresh fakes; its body runs as task 0 and
// waits for the tasks it spawned directly at the end (the structured wait).

// T is the state of one running example or spec case: the expect results, the first failure's
// code and a signature of the results (compared across schedules for E606).
type T struct {
	code     string
	failures []string
	sig      strings.Builder
}

// Expect records `expect cond`; text is the Beak source of the condition, at its location.
func (t *T) Expect(ok bool, text, at string) {
	fmt.Fprintf(&t.sig, "%v;", ok)
	if !ok {
		t.fail("expect failed: " + text + atText(at))
	}
}

// ExpectEq records `expect got==want` with Beak equality; a failure gives both in literal form.
func (t *T) ExpectEq(got, want any, text, at string) {
	ok := Eq(got, want)
	g := Literal(got)
	fmt.Fprintf(&t.sig, "%v %s;", ok, g)
	if !ok {
		t.fail("expect failed: " + text + ": expected " + Literal(want) + ", got " + g + atText(at))
	}
}

func atText(at string) string {
	if at == "" {
		return ""
	}
	return " at " + at
}

func (t *T) fail(msg string) {
	t.failures = append(t.failures, msg)
	if t.code == "" {
		t.code = "E601"
	}
}

// Test is one example or spec of a generated module. An example has Run; a spec has Spec, which
// decodes its own arguments (one JSON text per forall parameter, Names) and runs its lines, and
// the cases drawn by the interpreter's generators at build time. Types, when set, holds the
// parameters' descriptors, used only to show a failing input in text form.
type Test struct {
	Kind  string // "example" or "spec"
	Name  string
	Run   func(t *T)
	Spec  func(t *T, args []string)
	Seed  uint64
	Names []string
	Types []Type
	Cases [][]string
	Fail  string // generation stopped (E603 "cannot generate") after Cases
}

// Module is the tests of one generated module.
type Module struct {
	File  string
	Tests []Test
}

// Outcome is the result of an example or spec: Code is pass, E601, a trap code, E606 or E603;
// for E603 Cause is the failing line's code and Input the failing (unshrunk) input.
type Outcome struct {
	Code   string
	Cause  string
	Input  string
	Detail []string
}

// Line gives the outcome as a manifest field: CODE, or "E603 CAUSE|INPUT".
func (o Outcome) Line() string {
	if o.Code == "E603" && o.Cause != "" {
		return o.Code + " " + o.Cause + "|" + o.Input
	}
	return o.Code
}

var runMu sync.Mutex

// runRoot runs body as task 0 of a fresh scheduler under schedule mode with the effect context
// e, then waits for the tasks body spawned directly. It gives the trap that ended it (nil when
// none) and whether a task or channel was used.
func runRoot(mode int, e *Effects, body func()) (tr *Trap, used bool) {
	runMu.Lock()
	defer runMu.Unlock()
	oldS, oldFx := sched, fx
	s := newScheduler(mode)
	sched = s
	fx = e
	defer func() {
		if r := recover(); r != nil {
			switch r := r.(type) {
			case *Trap:
				tr = locate(r)
			case abortSignal:
				tr = &Trap{Code: "E901", Msg: "internal error: the root task was aborted"}
			default:
				tr = locate(&Trap{Code: "E901", Msg: fmt.Sprintf("internal error: %v", r)})
			}
		}
		s.finish()
		used = s.used
		sched, fx = oldS, oldFx
	}()
	body()
	s.waitFrame(s.tasks[0].frames[0])
	return nil, s.used
}

// runOnce runs one example or spec case with fresh fakes.
func runOnce(mode int, run func(t *T)) (*T, *Trap, bool) {
	t := &T{}
	tr, used := runRoot(mode, Fakes(), func() { run(t) })
	if tr != nil {
		fmt.Fprintf(&t.sig, "trap %s;", tr.Code)
	}
	return t, tr, used
}

func messages(t *T, tr *Trap) []string {
	out := append([]string{}, t.failures...)
	if tr != nil {
		out = append(out, "trap: "+tr.Error())
	}
	return out
}

// Schedules is how many schedules an example that used a task or channel runs under
// ($BEAK_SCHEDULES, default 3).
func Schedules() int {
	if n, err := strconv.Atoi(os.Getenv("BEAK_SCHEDULES")); err == nil && n > 0 {
		return n
	}
	return 3
}

// Run runs one example or spec as beak test does.
func Run(tc Test) Outcome {
	if tc.Kind == "spec" {
		return runSpec(tc)
	}
	t, tr, used := runOnce(0, tc.Run)
	o := Outcome{Code: "pass", Detail: messages(t, tr)}
	switch {
	case t.code != "":
		o.Code = t.code
	case tr != nil:
		o.Code = tr.Code
	}
	if used {
		for k := 1; k < Schedules(); k++ {
			t2, _, _ := runOnce(k, tc.Run)
			if t2.sig.String() != t.sig.String() {
				o.Code = "E606"
				o.Detail = append(o.Detail, fmt.Sprintf("result under schedule %d differs from schedule 0: %s vs %s",
					k, t2.sig.String(), t.sig.String()))
				break
			}
		}
	}
	return o
}

func runSpec(tc Test) Outcome {
	for i, c := range tc.Cases {
		args := c
		t, tr, _ := runOnce(0, func(t *T) { tc.Spec(t, args) })
		if t.code == "" && tr == nil {
			continue
		}
		cause := t.code
		if cause == "" {
			cause = tr.Code
		}
		input := specInput(tc, args)
		msg := fmt.Sprintf("spec failed for %s (case %d, seed %d, not shrunk)", input, i+1, tc.Seed)
		return Outcome{Code: "E603", Cause: cause, Input: input, Detail: append([]string{msg}, messages(t, tr)...)}
	}
	if tc.Fail != "" {
		return Outcome{Code: "E603", Detail: []string{tc.Fail}}
	}
	return Outcome{Code: "pass"}
}

// specInput gives a case as names=values: literal text when the descriptors are known, else
// the JSON texts.
func specInput(tc Test, args []string) (s string) {
	parts := make([]string, len(args))
	for i, a := range args {
		name := "?"
		if i < len(tc.Names) {
			name = tc.Names[i]
		}
		parts[i] = name + "=" + a
		if i < len(tc.Types) && tc.Types[i] != nil {
			func() {
				defer func() { _ = recover() }()
				parts[i] = name + "=" + Literal(Decode[any](tc.Types[i], a))
			}()
		}
	}
	return strings.Join(parts, " ")
}

// RunTest runs one example or spec and gives its outcome (pass, E601, a trap code, E606 or
// "E603 CAUSE") and the messages, one per line. Generated go tests call it.
func RunTest(file string, tc Test) (outcome string, detail string) {
	o := Run(tc)
	outcome = o.Code
	if o.Cause != "" {
		outcome += " " + o.Cause
	}
	detail = strings.Join(o.Detail, "\n")
	Report(file, tc, outcome, detail)
	return outcome, detail
}

// Main prints one line per example and spec of every module, file|kind|name|outcome (a failing
// spec: file|spec|name|E603 CAUSE|INPUT), and gives the exit code: 0, also when examples
// failed (the lines say so; the conformance harness compares them), 1 only when the output
// could not be written.
func Main(mods []Module) int {
	w := bufio.NewWriter(os.Stdout)
	for _, m := range mods {
		for _, tc := range m.Tests {
			o := Run(tc)
			fmt.Fprintf(w, "%s|%s|%s|%s\n", m.File, tc.Kind, tc.Name, o.Line())
		}
	}
	if err := w.Flush(); err != nil {
		return 1
	}
	return 0
}

// RunMain is the entry of a program: it installs the real effects, runs f as task 0 (waiting
// for the tasks it spawned), prints the text form of the result unless it is Unit and gives the
// exit code: 0, or 1 after a trap (printed on stderr as "trap CODE MSG at WHERE").
func RunMain(f func() any) int {
	var res any
	tr, _ := runRoot(0, Real(), func() { res = f() })
	if tr != nil {
		fmt.Fprintln(os.Stderr, "trap "+tr.Error())
		return 1
	}
	if _, unit := res.(Unit); !unit && res != nil {
		fmt.Println(Text(res))
	}
	return 0
}
