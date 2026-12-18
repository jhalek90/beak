package beakrt

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Effects (docs/semantics.md section 7, docs/go-target.md "Effects wiring"). The runtime holds
// one installed effect context, a package variable: the checker guarantees that only functions
// declaring an effect reach it, so it is never a parameter. Examples, specs and generated tests
// install fresh fakes for every run; a program installs Real() at its entry (RunMain).

// SplitMix64 is the generator of docs/semantics.md section 8 (random.int, schedules k > 0).
type SplitMix64 struct{ State uint64 }

// NewSplitMix64 gives a generator seeded with seed.
func NewSplitMix64(seed uint64) *SplitMix64 { return &SplitMix64{State: seed} }

// Next gives the next 64-bit value.
func (r *SplitMix64) Next() uint64 {
	r.State += 0x9e3779b97f4a7c15
	z := r.State
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

// Between gives an Int in [lo,hi) for lo < hi: lo + Next() mod (hi-lo), the width unsigned.
func (r *SplitMix64) Between(lo, hi int64) int64 {
	n := uint64(hi - lo)
	if n == 0 {
		return lo
	}
	return lo + int64(r.Next()%n)
}

// Db is the db effect: tables of Str keys. Bind a real database by implementing it (beak ships
// no driver); MemDb is the in-memory implementation.
type Db interface {
	Has(table, key string) Result[bool, string]
	Get(table, key string) Result[Opt[any], string]
	Insert(table, key string, value any) Result[Unit, string]
	Delete(table, key string) Result[Unit, string]
}

// Clock is the clock effect.
type Clock interface{ Now() int64 }

// Random is the random effect: Int(from, to) gives an Int in [from,to), from when to <= from.
type Random interface{ Int(from, to int64) int64 }

// Env is the env effect.
type Env interface{ Get(name string) Opt[string] }

// Fs is the fs effect.
type Fs interface {
	Read(path string) Result[string, string]
	Write(path, text string) Result[Unit, string]
}

// Log is the log effect.
type Log interface{ Info(msg string) }

// HTTP is the http effect.
type HTTP interface {
	Get(url string) Result[string, string]
}

// Effects is an effect context: one binding per effect module.
type Effects struct {
	Db     Db
	Clock  Clock
	Random Random
	Env    Env
	Fs     Fs
	Log    Log
	HTTP   HTTP
}

// Fakes gives the deterministic context of examples and specs (docs/semantics.md section 7).
func Fakes() *Effects {
	return &Effects{Db: NewMemDb(), Clock: &FakeClock{}, Random: NewSeededRandom(0), Env: &MemEnv{},
		Fs: &MemFiles{Files: map[string]string{}}, Log: &CaptureLog{}, HTTP: OfflineHTTP{}}
}

// Real gives the real world: Unix-millisecond clock, a randomly seeded SplitMix64, the process
// environment, real files (UTF-8, relative to the working directory), log lines on stderr,
// HTTP by net/http and an in-memory db (pass your own Db by setting the field).
func Real() *Effects {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return &Effects{Db: NewMemDb(), Clock: RealClock{}, Random: NewSeededRandom(binary.LittleEndian.Uint64(b[:])),
		Env: OsEnv{}, Fs: OsFs{}, Log: StderrLog{}, HTTP: NetHTTP{Timeout: 30 * time.Second}}
}

var fx = Fakes()

// Install installs an effect context for everything that runs from now on and gives the old one.
func Install(e *Effects) *Effects {
	old := fx
	fx = e
	return old
}

// Installed gives the installed effect context.
func Installed() *Effects { return fx }

// ---- the bindings ----

// listed marks a key listed by memdb that holds no value.
type listed struct{}

// MemDb is an in-memory store: the default fake and the default real binding.
type MemDb struct {
	Tables map[string]map[string]any
}

// NewMemDb gives an empty store.
func NewMemDb() *MemDb { return &MemDb{Tables: map[string]map[string]any{}} }

// Has implements Db.
func (d *MemDb) Has(table, key string) Result[bool, string] {
	_, ok := d.Tables[table][key]
	return Ok[bool, string](ok)
}

// Get implements Db.
func (d *MemDb) Get(table, key string) Result[Opt[any], string] {
	v, ok := d.Tables[table][key]
	if !ok {
		return Ok[Opt[any], string](None[any]())
	}
	if _, l := v.(listed); l {
		return Err[Opt[any]]("db: key " + key + " in " + table + " holds no value (it was only listed in memdb)")
	}
	return Ok[Opt[any], string](Some(v))
}

// Insert implements Db.
func (d *MemDb) Insert(table, key string, value any) Result[Unit, string] {
	if d.Tables[table] == nil {
		d.Tables[table] = map[string]any{}
	}
	d.Tables[table][key] = value
	return Ok[Unit, string](Unit{})
}

// Delete implements Db.
func (d *MemDb) Delete(table, key string) Result[Unit, string] {
	delete(d.Tables[table], key)
	return Ok[Unit, string](Unit{})
}

// FakeClock gives a fixed Int (the fake: 0).
type FakeClock struct{ T int64 }

// Now implements Clock.
func (c *FakeClock) Now() int64 { return c.T }

// RealClock gives the Unix time in milliseconds.
type RealClock struct{}

// Now implements Clock.
func (RealClock) Now() int64 { return time.Now().UnixMilli() }

// SeededRandom draws with SplitMix64 (the fake: seed 0).
type SeededRandom struct{ rng *SplitMix64 }

// NewSeededRandom gives a SeededRandom with that seed.
func NewSeededRandom(seed uint64) *SeededRandom { return &SeededRandom{rng: NewSplitMix64(seed)} }

// Int implements Random.
func (r *SeededRandom) Int(from, to int64) int64 {
	if to <= from {
		return from
	}
	return r.rng.Between(from, to)
}

// MemEnv reads variables from a map (the fake: empty).
type MemEnv struct{ Vars map[string]string }

// Get implements Env.
func (e *MemEnv) Get(name string) Opt[string] {
	if v, ok := e.Vars[name]; ok {
		return Some(v)
	}
	return None[string]()
}

// OsEnv reads the process environment.
type OsEnv struct{}

// Get implements Env.
func (OsEnv) Get(name string) Opt[string] {
	if v, ok := os.LookupEnv(name); ok {
		return Some(v)
	}
	return None[string]()
}

// MemFiles is an in-memory file system: path to text (the fake: empty).
type MemFiles struct{ Files map[string]string }

// Read implements Fs.
func (f *MemFiles) Read(path string) Result[string, string] {
	if v, ok := f.Files[path]; ok {
		return Ok[string, string](v)
	}
	return Err[string]("fs: no such file: " + path)
}

// Write implements Fs.
func (f *MemFiles) Write(path, text string) Result[Unit, string] {
	f.Files[path] = text
	return Ok[Unit, string](Unit{})
}

// OsFs reads and writes real files as UTF-8, relative to the working directory.
type OsFs struct{}

func fsErr(err error, path string) string {
	var pe *os.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	return "fs: " + err.Error() + ": " + path
}

// Read implements Fs.
func (OsFs) Read(path string) Result[string, string] {
	data, err := os.ReadFile(path)
	if err != nil {
		return Err[string](fsErr(err, path))
	}
	if !utf8.Valid(data) {
		return Err[string]("fs: not UTF-8 text: " + path)
	}
	return Ok[string, string](string(data))
}

// Write implements Fs.
func (OsFs) Write(path, text string) Result[Unit, string] {
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		return Err[Unit](fsErr(err, path))
	}
	return Ok[Unit, string](Unit{})
}

// CaptureLog keeps the lines (the fake).
type CaptureLog struct{ Lines []string }

// Info implements Log.
func (l *CaptureLog) Info(msg string) { l.Lines = append(l.Lines, msg) }

// StderrLog writes each line to standard error.
type StderrLog struct{}

// Info implements Log.
func (StderrLog) Info(msg string) { fmt.Fprintln(os.Stderr, msg) }

// OfflineHTTP always gives Err (the fake: no network in tests).
type OfflineHTTP struct{}

// Get implements HTTP.
func (OfflineHTTP) Get(url string) Result[string, string] {
	return Err[string]("http: no network in beak test (" + url + ")")
}

// NetHTTP is http.get by net/http: Ok(body) for a 2xx answer, Err otherwise.
type NetHTTP struct{ Timeout time.Duration }

// Get implements HTTP.
func (h NetHTTP) Get(url string) Result[string, string] {
	c := &http.Client{Timeout: h.Timeout}
	resp, err := c.Get(url)
	if err != nil {
		return Err[string]("http: " + err.Error() + " (" + url + ")")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return Err[string]("http: status " + strconv.Itoa(resp.StatusCode) + " (" + url + ")")
	}
	if err != nil {
		return Err[string]("http: " + err.Error() + " (" + url + ")")
	}
	return Ok[string, string](strings.ToValidUTF8(string(body), "\uFFFD"))
}

// ---- the effect operations generated code calls ----

// DbHas is db.has.
func DbHas(table, key string) Result[bool, string] { return fx.Db.Has(table, key) }

// DbGet is db.get: the stored value as T.
func DbGet[T any](table, key string) Result[Opt[T], string] {
	r := fx.Db.Get(table, key)
	if !r.Ok {
		return Err[Opt[T]](r.Error)
	}
	if !r.Value.Ok {
		return Ok[Opt[T], string](None[T]())
	}
	v, ok := r.Value.Value.(T)
	if !ok {
		return Err[Opt[T]]("db: key " + key + " in " + table + " holds a value of another type")
	}
	return Ok[Opt[T], string](Some(v))
}

// DbInsert is db.insert.
func DbInsert(table, key string, value any) Result[Unit, string] {
	return fx.Db.Insert(table, key, value)
}

// DbDelete is db.delete.
func DbDelete(table, key string) Result[Unit, string] { return fx.Db.Delete(table, key) }

// ClockNow is clock.now.
func ClockNow() int64 { return fx.Clock.Now() }

// RandomInt is random.int.
func RandomInt(from, to int64) int64 { return fx.Random.Int(from, to) }

// EnvGet is env.get.
func EnvGet(name string) Opt[string] { return fx.Env.Get(name) }

// FsRead is fs.read.
func FsRead(path string) Result[string, string] { return fx.Fs.Read(path) }

// FsWrite is fs.write.
func FsWrite(path, text string) Result[Unit, string] { return fx.Fs.Write(path, text) }

// LogInfo is log.info.
func LogInfo(msg string) Unit {
	fx.Log.Info(msg)
	return Unit{}
}

// HttpGet is http.get.
func HttpGet(url string) Result[string, string] { return fx.HTTP.Get(url) }

// LogLines gives the lines captured by the installed fake log (nil for another binding).
func LogLines() []string {
	if l, ok := fx.Log.(*CaptureLog); ok {
		return l.Lines
	}
	return nil
}

// ---- fakes as values ----

// Fake is the value of memdb(...), fixed_clock(n), seeded(n) and mem_fs(...): a record with one
// Beak field, effect. `given NAME=fake` installs it (InstallFake).
type Fake struct {
	Effect string `beak:"effect"`
	data   any
}

// BeakName implements Record.
func (Fake) BeakName() string { return "Fake" }

// Memdb is memdb(tables): each table lists keys that exist but hold no value.
func Memdb(tables Map[string, []string]) Fake {
	d := map[string][]string{}
	for i := 0; i < tables.Len(); i++ {
		d[tables.Key(i)] = append([]string{}, tables.Val(i)...)
	}
	return Fake{Effect: "db", data: d}
}

// FixedClock is fixed_clock(now).
func FixedClock(now int64) Fake { return Fake{Effect: "clock", data: now} }

// Seeded is seeded(seed): SplitMix64 seeded with the two's complement of seed.
func Seeded(seed int64) Fake { return Fake{Effect: "random", data: uint64(seed)} }

// MemFs is mem_fs(files).
func MemFs(files Map[string, string]) Fake {
	d := map[string]string{}
	for i := 0; i < files.Len(); i++ {
		d[files.Key(i)] = files.Val(i)
	}
	return Fake{Effect: "fs", data: d}
}

// InstallFake is `given NAME=fake`: it replaces that effect of the installed context (a fake
// for another effect is ignored).
func InstallFake(effect string, f Fake) {
	if f.Effect != effect {
		return
	}
	switch effect {
	case "db":
		db := NewMemDb()
		for t, keys := range f.data.(map[string][]string) {
			m := map[string]any{}
			for _, k := range keys {
				m[k] = listed{}
			}
			db.Tables[t] = m
		}
		fx.Db = db
	case "clock":
		fx.Clock = &FakeClock{T: f.data.(int64)}
	case "random":
		fx.Random = NewSeededRandom(f.data.(uint64))
	case "fs":
		files := map[string]string{}
		for p, t := range f.data.(map[string]string) {
			files[p] = t
		}
		fx.Fs = &MemFiles{Files: files}
	}
}
