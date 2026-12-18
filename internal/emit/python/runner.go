package python

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jhalek90/beak/internal/emit"
)

// candidates are the interpreter commands tried in order; BEAK_PYTHON (a command line) wins.
var candidates = [][]string{{"python3"}, {"python"}, {"py", "-3"}}

// Toolchain finds a Python of at least MinVersion and gives its version.
func (e *Emitter) Toolchain() (string, error) {
	var tries [][]string
	if e.Python != nil {
		tries = append(tries, e.Python)
	}
	if env := strings.Fields(os.Getenv("BEAK_PYTHON")); len(env) > 0 {
		tries = append(tries, env)
	}
	tries = append(tries, candidates...)
	var seen []string
	for _, c := range tries {
		out, err := exec.Command(c[0], append(c[1:], "-c", "import sys;print('%d.%d.%d'%sys.version_info[:3])")...).Output()
		if err != nil {
			continue
		}
		v := strings.TrimSpace(string(out))
		seen = append(seen, strings.Join(c, " ")+" "+v)
		if versionAtLeast(v, 3, 10) {
			e.Python = c
			return v, nil
		}
	}
	if len(seen) > 0 {
		return "", fmt.Errorf("no Python 3.10 or newer found (found %s); set BEAK_PYTHON", strings.Join(seen, ", "))
	}
	return "", fmt.Errorf("no Python found (tried python3, python, py -3); install Python 3.10+ or set BEAK_PYTHON")
}

func versionAtLeast(v string, major, minor int) bool {
	parts := strings.Split(v, ".")
	if len(parts) < 2 {
		return false
	}
	a, err1 := strconv.Atoi(parts[0])
	b, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return false
	}
	return a > major || (a == major && b >= minor)
}

func (e *Emitter) command(dir string, args ...string) *exec.Cmd {
	c := exec.Command(e.Python[0], append(append([]string{}, e.Python[1:]...), args...)...)
	c.Dir = dir
	c.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1", "PYTHONIOENCODING=utf-8", "PYTHONUTF8=1")
	return c
}

// compileScript compiles every file named on the command line without writing bytecode.
const compileScript = `import sys
bad = 0
for p in sys.argv[1:]:
    with open(p, encoding="utf-8") as f:
        src = f.read()
    try:
        compile(src, p, "exec")
    except SyntaxError as e:
        bad += 1
        print(f"{p}:{e.lineno}: {e.msg}")
sys.exit(1 if bad else 0)
`

// Compile checks that every generated .py file compiles (python's own parser, no bytecode
// written into dist/).
func (e *Emitter) Compile(dir string, files []emit.File) error {
	if e.Python == nil {
		if _, err := e.Toolchain(); err != nil {
			return err
		}
	}
	args := []string{"-c", compileScript}
	for _, f := range files {
		if strings.HasSuffix(f.Path, ".py") {
			args = append(args, filepath.FromSlash(f.Path))
		}
	}
	var out bytes.Buffer
	c := e.command(dir, args...)
	c.Stdout, c.Stderr = &out, &out
	if err := c.Run(); err != nil {
		return fmt.Errorf("generated Python does not compile:\n%s", out.String())
	}
	return nil
}

// RunExamples runs `python -m <package>` in dir and gives its manifest lines.
func (e *Emitter) RunExamples(dir string, cfg emit.Config) ([]string, error) {
	if e.Python == nil {
		if _, err := e.Toolchain(); err != nil {
			return nil, err
		}
	}
	var out, errOut bytes.Buffer
	c := e.command(dir, "-m", cfg.Package)
	c.Stdout, c.Stderr = &out, &errOut
	done := make(chan error, 1)
	if err := c.Start(); err != nil {
		return nil, err
	}
	go func() { done <- c.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return nil, fmt.Errorf("python -m %s: %v\n%s", cfg.Package, err, errOut.String())
		}
	case <-time.After(5 * time.Minute):
		_ = c.Process.Kill()
		return nil, fmt.Errorf("python -m %s: timed out", cfg.Package)
	}
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(out.String(), "\r\n", "\n"), "\n") {
		if l != "" {
			lines = append(lines, l)
		}
	}
	return lines, nil
}

// TestResult is one generated unittest test, as the runtime reports it to $BEAK_REPORT.
type TestResult struct {
	Kind    string   `json:"kind"` // example or spec
	File    string   `json:"file"`
	Name    string   `json:"name"`
	Outcome string   `json:"outcome"` // pass, E601, a trap code, E603, E606
	Detail  []string `json:"detail"`
	Cause   string   `json:"cause"` // specs: the failing line's code
	Input   string   `json:"input"` // specs: the failing (unshrunk) input
}

// RunTests runs the generated unittest tests in dir (python -m unittest discover -s tests) and
// gives one result per example and spec, in the order unittest ran them. A failing test is a
// result, not an error; an error means the tests could not run.
func (e *Emitter) RunTests(dir string) ([]TestResult, error) {
	if e.Python == nil {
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
	var out bytes.Buffer
	c := e.command(dir, "-m", "unittest", "discover", "-s", "tests")
	c.Env = append(c.Env, "BEAK_REPORT="+rep.Name())
	c.Stdout, c.Stderr = &out, &out
	if err := c.Start(); err != nil {
		return nil, err
	}
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	select {
	case <-done:
	case <-time.After(10 * time.Minute):
		_ = c.Process.Kill()
		return nil, fmt.Errorf("python -m unittest: timed out")
	}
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
	if len(res) == 0 && strings.Contains(out.String(), "Error") {
		return nil, fmt.Errorf("python -m unittest:\n%s", out.String())
	}
	return res, nil
}
