package beakrt

import (
	"regexp"
	"strings"
	"sync"
)

// The portable regex dialect (semantics.md 9): full matches, ASCII classes; Go's regexp is RE2,
// the dialect's model. A pattern outside the dialect or one that does not compile never matches.

var (
	reCache = map[string]*regexp.Regexp{}
	reMu    sync.Mutex
)

// reDialectOK reports whether pat stays inside the portable dialect (as the checker's
// types.ReDialectOK).
func reDialectOK(pat string) bool {
	for i := 0; i < len(pat); i++ {
		switch pat[i] {
		case '\\':
			if i+1 < len(pat) && strings.ContainsRune("pPQECAz", rune(pat[i+1])) {
				return false
			}
			i++
		case '(':
			if i+1 < len(pat) && pat[i+1] == '?' && !(i+2 < len(pat) && pat[i+2] == ':') {
				return false
			}
		case '[':
			if strings.HasPrefix(pat[i:], "[[:") || strings.HasPrefix(pat[i:], "[^[:") {
				return false
			}
		}
	}
	return true
}

// compileRe compiles pat for a full match; nil when it is outside the dialect or bad.
func compileRe(pat string) *regexp.Regexp {
	reMu.Lock()
	defer reMu.Unlock()
	if re, ok := reCache[pat]; ok {
		return re
	}
	var re *regexp.Regexp
	if reDialectOK(pat) {
		re, _ = regexp.Compile(`^(?:` + pat + `)$`)
	}
	reCache[pat] = re
	return re
}

// Matches is matches(s, pattern): a full match in the portable dialect.
func Matches(s, pat string) bool {
	re := compileRe(pat)
	return re != nil && re.MatchString(s)
}
