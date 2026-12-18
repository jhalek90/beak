package beakrt

import (
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// The source map: a trap raised inside the runtime (Int overflow, division, conversions,
// channels, deadlock) carries no Beak location of its own. Every generated file registers a line
// table, Go line -> Beak location, and when a trap without one is recovered, locate walks the
// panicking goroutine's stack to the innermost frame of a generated file and names the Beak
// statement there.

type srcEntry struct {
	line int
	at   string
}

type srcFile struct {
	beak  string
	lines []srcEntry // ascending by line
}

var (
	srcMu    sync.Mutex
	srcFiles = map[string]*srcFile{} // goFile ("ingest/ingest.go") -> table
)

// SourceMap registers the line table of a generated file. goFile is its path relative to the
// module root with forward slashes ("ingest/ingest.go"), beakFile the Beak source
// ("ingest.beak"), table "goLine=AT;goLine=AT;..." with AT the Beak location of the statement
// starting at that Go line ("12:5 #3f"; no ';'). A trap located through it gets At
// "beakFile:AT". It gives true, so a generated file can call it as `var _ = rt.SourceMap(...)`.
func SourceMap(goFile, beakFile, table string) bool {
	f := &srcFile{beak: beakFile}
	for _, part := range strings.Split(table, ";") {
		l, at, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(l))
		if err != nil {
			continue
		}
		f.lines = append(f.lines, srcEntry{line: n, at: at})
	}
	sort.SliceStable(f.lines, func(i, j int) bool { return f.lines[i].line < f.lines[j].line })
	srcMu.Lock()
	srcFiles[strings.TrimPrefix(goFile, "/")] = f
	srcMu.Unlock()
	return true
}

// lookupSrc gives the Beak location of a Go file and line, or "".
func lookupSrc(file string, line int) string {
	file = strings.ReplaceAll(file, "\\", "/")
	srcMu.Lock()
	defer srcMu.Unlock()
	for name, f := range srcFiles {
		if file != name && !strings.HasSuffix(file, "/"+name) {
			continue
		}
		i := sort.Search(len(f.lines), func(i int) bool { return f.lines[i].line > line }) - 1
		if i < 0 {
			return f.beak
		}
		return f.beak + ":" + f.lines[i].at
	}
	return ""
}

// locate sets t.At from the stack when the trap site did not give it. Call it while the
// panicking goroutine's stack is still there: in a deferred function that recovered it.
func locate(t *Trap) *Trap {
	if t == nil || t.At != "" {
		return t
	}
	srcMu.Lock()
	empty := len(srcFiles) == 0
	srcMu.Unlock()
	if empty {
		return t
	}
	pcs := make([]uintptr, 128)
	n := runtime.Callers(1, pcs)
	frames := runtime.CallersFrames(pcs[:n])
	for {
		fr, more := frames.Next()
		if at := lookupSrc(fr.File, fr.Line); at != "" {
			t.At = at
			return t
		}
		if !more {
			break
		}
	}
	return t
}
