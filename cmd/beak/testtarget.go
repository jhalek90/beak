package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"strconv"
	"strings"

	"github.com/jhalek90/beak/internal/conform"
	"github.com/jhalek90/beak/internal/emit"
	"github.com/jhalek90/beak/internal/emit/golang"
	"github.com/jhalek90/beak/internal/emit/python"
	"github.com/jhalek90/beak/internal/interp"
	"github.com/jhalek90/beak/internal/ir"
	"github.com/jhalek90/beak/internal/types"
)

// targetResult is one generated test's result, whichever target ran it.
type targetResult struct {
	Kind, File, Name, Outcome, Cause string
	Detail                           []string
}

// testRunner is a target that can run its generated tests.
type testRunner interface {
	emit.Emitter
	Toolchain() (string, error)
	runTests(dir string) ([]targetResult, error)
}

type pythonTests struct{ *python.Emitter }

func (p pythonTests) runTests(dir string) ([]targetResult, error) {
	rs, err := p.RunTests(dir)
	var out []targetResult
	for _, r := range rs {
		out = append(out, targetResult{Kind: r.Kind, File: r.File, Name: r.Name, Outcome: r.Outcome, Cause: r.Cause, Detail: r.Detail})
	}
	return out, err
}

type goTests struct{ *golang.Emitter }

func (g goTests) runTests(dir string) ([]targetResult, error) {
	rs, err := g.RunTests(dir)
	var out []targetResult
	for _, r := range rs {
		code, cause, _ := strings.Cut(r.Outcome, " ")
		var detail []string
		for _, l := range strings.Split(r.Detail, "\n") {
			if strings.TrimSpace(l) != "" {
				detail = append(detail, l)
			}
		}
		out = append(out, targetResult{Kind: r.Kind, File: r.File, Name: r.Name, Outcome: code, Cause: cause, Detail: detail})
	}
	return out, err
}

// testTarget is beak test --target python|go: emit the checked files into a temporary
// directory, run the generated tests with the target toolchain (unittest, go test) and print the
// summary beak test prints.
func testTarget(target string, all, mine []*types.Info, errors int, opt interp.Options, jsonOut bool, stdout, stderr io.Writer) int {
	var e testRunner = pythonTests{&python.Emitter{}}
	if target == "go" {
		e = goTests{&golang.Emitter{}}
	}
	ver, err := e.Toolchain()
	if err != nil {
		fmt.Fprintf(stderr, "beak test: %v\n", err)
		return exitEnv
	}
	prog, err := ir.Lower(all)
	if err != nil {
		fmt.Fprintf(stderr, "beak test: %v\n", err)
		return exitInternal
	}
	specs := conform.SpecInputsWith(all, opt.Cases, opt.Seed, opt.HasSeed)
	cfg := emit.Config{Package: "beak_test", Version: Version, Specs: specs}
	files, err := e.Emit(prog, cfg)
	if err != nil {
		fmt.Fprintf(stderr, "beak test: %s: %v\n", target, err)
		return exitInternal
	}
	files = append(files, e.Runtime(cfg)...)
	dir, err := os.MkdirTemp("", "beak-test-"+target+"-")
	if err != nil {
		fmt.Fprintf(stderr, "beak test: %v\n", err)
		return exitEnv
	}
	defer os.RemoveAll(dir)
	if err := conform.Write(dir, files); err != nil {
		fmt.Fprintf(stderr, "beak test: %v\n", err)
		return exitEnv
	}
	if opt.Schedules > 0 {
		os.Setenv("BEAK_SCHEDULES", strconv.Itoa(opt.Schedules))
		defer os.Unsetenv("BEAK_SCHEDULES")
	}
	results, err := e.runTests(dir)
	if err != nil {
		fmt.Fprintf(stderr, "beak test: %v\n", err)
		return exitInternal
	}
	byFile := map[string][]targetResult{}
	for _, r := range results {
		if opt.Filter != "" && !strings.Contains(r.Name, opt.Filter) {
			continue
		}
		byFile[r.File] = append(byFile[r.File], r)
	}
	examples, nspecs, failed, internal := 0, 0, 0, false
	for _, info := range mine {
		rs := byFile[path.Base(info.File.Name)]
		fe, fs, ff := 0, 0, 0
		for _, r := range rs {
			if r.Kind == "example" {
				fe++
			} else {
				fs++
			}
			pass := r.Outcome == "pass"
			if !pass {
				ff++
				if r.Outcome == "E901" {
					internal = true
				}
				if !jsonOut {
					head := r.Outcome
					if r.Cause != "" {
						head += " (" + r.Cause + ")"
					}
					fmt.Fprintf(stdout, "%s: %s %s %q failed on %s:\n", info.File.Name, head, r.Kind, r.Name, target)
					for _, d := range r.Detail {
						fmt.Fprintf(stdout, "  %s\n", d)
					}
				}
			}
			if jsonOut {
				j := testResultJSON{Test: r.Kind, File: info.File.Name, Name: r.Name, Pass: pass}
				if in := specs[emit.SpecKey(info.File.AST.Module.Name, r.Name)]; r.Kind == "spec" && in != nil {
					j.Cases = len(in.Cases)
					j.Seed = strconv.FormatUint(in.Seed, 10)
				}
				b, _ := json.Marshal(j)
				fmt.Fprintln(stdout, string(b))
			}
		}
		examples += fe
		nspecs += fs
		failed += ff
		if !jsonOut {
			status := "ok  "
			if ff > 0 {
				status = "FAIL"
			}
			fmt.Fprintf(stdout, "%s %s: %d example(s), %d spec(s), %d failed\n", status, info.File.Name, fe, fs, ff)
		}
	}
	if !jsonOut {
		fmt.Fprintf(stderr, "beak test --target %s (%s %s): %d example(s), %d spec(s), %d failed, %d check error(s)\n",
			target, target, ver, examples, nspecs, failed, errors)
	}
	switch {
	case internal:
		return exitInternal
	case errors > 0 || failed > 0:
		return exitProblems
	}
	return exitOK
}
