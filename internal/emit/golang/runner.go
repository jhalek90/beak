package golang

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/jhalek90/beak/internal/emit"
)

// Toolchain finds the go command (BEAK_GO, else go on the PATH) and gives its version.
func (e *Emitter) Toolchain() (string, error) {
	cmd := os.Getenv("BEAK_GO")
	if cmd == "" {
		cmd = "go"
	}
	out, err := exec.Command(cmd, "env", "GOVERSION").Output()
	if err != nil {
		return "", fmt.Errorf("no Go toolchain found (%s env GOVERSION: %v); install Go 1.22+ or set BEAK_GO", cmd, err)
	}
	v := strings.TrimPrefix(strings.TrimSpace(string(out)), "go")
	e.Go = cmd
	return v, nil
}

func (e *Emitter) command(dir string, args ...string) *exec.Cmd {
	c := exec.Command(e.Go, args...)
	c.Dir = dir
	c.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=", "GOTOOLCHAIN=local", "GO111MODULE=on")
	return c
}

func (e *Emitter) run(c *exec.Cmd, limit time.Duration) (string, error) {
	var out bytes.Buffer
	c.Stdout, c.Stderr = &out, &out
	if err := c.Start(); err != nil {
		return "", err
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	select {
	case err := <-done:
		return out.String(), err
	case <-time.After(limit):
		_ = c.Process.Kill()
		return out.String(), fmt.Errorf("timed out after %v", limit)
	}
}

// Compile vets (and so type-checks) every generated package with go vet.
func (e *Emitter) Compile(dir string, files []emit.File) error {
	if e.Go == "" {
		if _, err := e.Toolchain(); err != nil {
			return err
		}
	}
	out, err := e.run(e.command(dir, "vet", "./..."), 10*time.Minute)
	if err != nil {
		return fmt.Errorf("generated Go does not pass go vet: %v\n%s", err, out)
	}
	return nil
}

// binary builds the package's main command into a temporary directory.
func (e *Emitter) binary(dir string) (string, func(), error) {
	tmp, err := os.MkdirTemp("", "beak-go-bin-")
	if err != nil {
		return "", nil, err
	}
	bin := filepath.Join(tmp, "beakrun")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	out, err := e.run(e.command(dir, "build", "-o", bin, "."), 10*time.Minute)
	if err != nil {
		os.RemoveAll(tmp)
		return "", nil, fmt.Errorf("go build: %v\n%s", err, out)
	}
	return bin, func() { os.RemoveAll(tmp) }, nil
}

// RunExamples builds the package's main and runs it: one manifest line per example and spec.
func (e *Emitter) RunExamples(dir string, cfg emit.Config) ([]string, error) {
	if e.Go == "" {
		if _, err := e.Toolchain(); err != nil {
			return nil, err
		}
	}
	bin, cleanup, err := e.binary(dir)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	return e.runLines(bin, dir)
}

func (e *Emitter) runLines(bin, dir string) ([]string, error) {
	c := exec.Command(bin)
	c.Dir = dir
	var out, errOut bytes.Buffer
	c.Stdout, c.Stderr = &out, &errOut
	if err := c.Start(); err != nil {
		return nil, err
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return nil, fmt.Errorf("%s: %v\n%s", filepath.Base(bin), err, errOut.String())
		}
	case <-time.After(5 * time.Minute):
		_ = c.Process.Kill()
		return nil, fmt.Errorf("%s: timed out", filepath.Base(bin))
	}
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(out.String(), "\r\n", "\n"), "\n") {
		if l != "" {
			lines = append(lines, l)
		}
	}
	return lines, nil
}

// TestResult is one generated go test, as the runtime reports it to $BEAK_REPORT.
type TestResult struct {
	Kind    string `json:"kind"` // example or spec
	File    string `json:"file"`
	Name    string `json:"name"`
	Outcome string `json:"outcome"` // pass, E601, a trap code, E606, E603 CAUSE
	Detail  string `json:"detail"`
}

// RunTests runs the generated go tests in dir (go test ./...) and gives one result per example
// and spec. A failing test is a result, not an error.
func (e *Emitter) RunTests(dir string) ([]TestResult, error) {
	if e.Go == "" {
		if _, err := e.Toolchain(); err != nil {
			return nil, err
		}
	}
	rep, err := os.CreateTemp("", "beak-report-*.jsonl")
	if err != nil {
		return nil, err
	}
	rep.Close()
	defer os.Remove(rep.Name())
	c := e.command(dir, "test", "-count=1", "./...")
	c.Env = append(c.Env, "BEAK_REPORT="+rep.Name())
	out, runErr := e.run(c, 10*time.Minute)
	data, err := os.ReadFile(rep.Name())
	if err != nil {
		return nil, err
	}
	var res []TestResult
	for _, l := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		var r TestResult
		if err := json.Unmarshal([]byte(l), &r); err != nil {
			return nil, fmt.Errorf("bad test report line %q: %v", l, err)
		}
		res = append(res, r)
	}
	if len(res) == 0 && runErr != nil {
		return nil, fmt.Errorf("go test: %v\n%s", runErr, out)
	}
	return res, nil
}
