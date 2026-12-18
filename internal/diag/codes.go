package diag

import "sort"

// Info describes one diagnostic code for `beak explain`.
type Info struct {
	Code    string
	Title   string // short meaning, as in spec.md section 13
	Checked string // the milestone that reports it ("M1a" when the toolchain checks it now)
	Explain string // cause and usual fix; empty for codes not checked yet
	Wrong   string // a tiny wrong example (Beak text), optional
	Right   string // the same example fixed, optional
}

var registry = map[string]Info{}

func register(infos ...Info) {
	for _, in := range infos {
		registry[in.Code] = in
	}
}

// Lookup finds a code (E107, W305).
func Lookup(code string) (Info, bool) {
	in, ok := registry[code]
	return in, ok
}

// All gives every known code in order.
func All() []Info {
	out := make([]Info, 0, len(registry))
	for _, in := range registry {
		out = append(out, in)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}
