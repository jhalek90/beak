package beakrt

import (
	"strings"
	"unicode/utf8"
)

// Strings count code points (semantics.md 4); comparison is byte order, which equals code-point
// order for UTF-8.

// LenStr is len(s) in code points.
func LenStr(s string) int64 { return int64(utf8.RuneCountInString(s)) }

func runeSlice(s string, from, to int64) string {
	n := LenStr(s)
	from, to = clamp(from, n), clamp(to, n)
	if from >= to {
		return ""
	}
	i := int64(0)
	start, end := len(s), len(s)
	for off := range s {
		if i == from {
			start = off
		}
		if i == to {
			end = off
			break
		}
		i++
	}
	return s[start:end]
}

// AtStr gives the code point at i as a one-character string, None outside [0,len).
func AtStr(s string, i int64) Opt[string] {
	if i < 0 || i >= LenStr(s) {
		return None[string]()
	}
	return Some(runeSlice(s, i, i+1))
}

// SliceStr gives code points [a,b) after clamping.
func SliceStr(s string, a, b int64) string { return runeSlice(s, a, b) }

// FindStr gives the code-point index of the first occurrence of part.
func FindStr(s, part string) Opt[int64] {
	i := strings.Index(s, part)
	if i < 0 {
		return None[int64]()
	}
	return Some(int64(utf8.RuneCountInString(s[:i])))
}

// Split splits at every sep (empty parts kept); an empty sep splits into code points.
func Split(s, sep string) []string { return strings.Split(s, sep) }

// Join puts sep between the elements.
func Join(xs []string, sep string) string { return strings.Join(xs, sep) }

const asciiSpace = " \t\n\r\v\f"

// Trim removes ASCII whitespace at both ends.
func Trim(s string) string { return strings.Trim(s, asciiSpace) }

func mapASCII(s string, lo, hi rune, d rune) string {
	var b strings.Builder
	for _, r := range s {
		if r >= lo && r <= hi {
			r += d
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Lower changes A-Z only.
func Lower(s string) string { return mapASCII(s, 'A', 'Z', 'a'-'A') }

// Upper changes a-z only.
func Upper(s string) string { return mapASCII(s, 'a', 'z', 'A'-'a') }

// StartsWith is starts_with.
func StartsWith(s, p string) bool { return strings.HasPrefix(s, p) }

// EndsWith is ends_with.
func EndsWith(s, p string) bool { return strings.HasSuffix(s, p) }

// Replace replaces every non-overlapping occurrence from the left; an empty old gives s.
func Replace(s, old, new string) string {
	if old == "" {
		return s
	}
	return strings.ReplaceAll(s, old, new)
}

// HttpReply is http.reply(status, value): Response{status, body: json.encode(value)}.
func HttpReply(status int64, v any) Response {
	return Response{Status: status, Body: JsonEncode(v)}
}
