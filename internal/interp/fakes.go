package interp

// Fakes for effects in examples and specs (spec.md 10.4, docs/semantics.md section 7).

// splitMix is the SplitMix64 generator: every emitter reproduces random.int and the spec
// generators with it (docs/semantics.md section 8).
type splitMix struct{ state uint64 }

func newSplitMix(seed uint64) *splitMix { return &splitMix{state: seed} }

func (r *splitMix) next() uint64 {
	r.state += 0x9e3779b97f4a7c15
	z := r.state
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

// intn draws an integer in [0,n) for n > 0 (n up to 2^64-1 as a uint64).
func (r *splitMix) intn(n uint64) uint64 {
	if n == 0 {
		return 0
	}
	return r.next() % n
}

// between draws an Int in [lo,hi) for lo < hi.
func (r *splitMix) between(lo, hi int64) int64 {
	return lo + int64(r.intn(uint64(hi-lo)))
}

type fake struct {
	effect string
	tables map[string]map[string]Value
	now    int64
	seed   int64
	files  map[string]string
}

type fakes struct {
	tables map[string]map[string]Value // db: table -> key -> value (nil: a key known from memdb)
	now    int64
	rng    *splitMix
	env    map[string]string
	files  map[string]string
	log    []string
}

func defaultFakes() *fakes {
	return &fakes{tables: map[string]map[string]Value{}, rng: newSplitMix(0), env: map[string]string{},
		files: map[string]string{}}
}

func (f *fakes) install(k *fake) {
	switch k.effect {
	case "db":
		f.tables = map[string]map[string]Value{}
		for t, keys := range k.tables {
			m := map[string]Value{}
			for key, v := range keys {
				m[key] = v
			}
			f.tables[t] = m
		}
	case "clock":
		f.now = k.now
	case "random":
		f.rng = newSplitMix(uint64(k.seed))
	case "fs":
		f.files = map[string]string{}
		for p, t := range k.files {
			f.files[p] = t
		}
	}
}

func fakeValue(k *fake) *Record {
	return &Record{Decl: fakeDecl, Fields: []Value{k.effect}, fake: k}
}
