package beakrt

import "fmt"

// The task scheduler (spec.md section 9, docs/semantics.md section 6), a port of the reference
// interpreter's (internal/interp/sched.go; keep the two in step). Each Beak task runs on its own
// goroutine, but exactly one runs at a time: control passes explicitly through each task's wake
// channel (a baton), so a run is deterministic. A task runs until it blocks (send on a full
// channel, recv on an empty open one, wait on an unfinished task, select with no ready arm and
// no else, the structured wait at the end of a call of a function with the task effect) or ends.
// Then the scheduler picks the next task:
//
//   - schedule 0: the first runnable task after the current one in creation order, wrapping
//     around (round robin);
//   - schedule k > 0: a task drawn from the runnable ones by SplitMix64 seeded with k, and every
//     task operation (spawn, send, recv, close, select) also yields first.
//
// When no task can run and some are blocked, the run traps with E604 (deadlock). A trap in any
// task ends the whole run. Programs (RunMain) use the same scheduler under schedule 0, so real
// runs are deterministic too; Beak tasks never run in parallel.

// Frame is a call of a function with the task effect: the tasks it spawned, for the structured
// wait (D10). Generated code calls Enter at the start of such a call and Leave before its ens.
type Frame struct{ spawned []*task }

type task struct {
	id     int
	wake   chan bool // true: go on; false: the run is over, unwind
	done   bool
	cond   func() bool // nil while runnable; else the task blocks until it holds
	frames []*Frame
}

func (t *task) runnable() bool { return !t.done && (t.cond == nil || t.cond()) }

// Task is a Beak Task<T>: wait(t) gives its result.
type Task[T any] struct {
	t      *task
	result T
}

// BeakOpaque gives the text form of a task.
func (*Task[T]) BeakOpaque() string { return "<task>" }

type abortSignal struct{}

type scheduler struct {
	tasks  []*task
	cur    *task
	mode   int
	rng    *SplitMix64
	used   bool  // a task or channel was made: the run depends on the schedule
	failed *Trap // a trap in a task, delivered to the root
}

func newScheduler(mode int) *scheduler {
	s := &scheduler{mode: mode}
	if mode > 0 {
		s.rng = NewSplitMix64(uint64(mode))
	}
	root := &task{id: 0, wake: make(chan bool, 1), frames: []*Frame{{}}}
	s.tasks = []*task{root}
	s.cur = root
	return s
}

// sched is the scheduler of the current run (a default one for code called outside a run).
var sched = newScheduler(0)

// pick chooses the next task to run after from (from may be blocked, runnable or done).
func (s *scheduler) pick(from *task) *task {
	var cands []*task
	n := len(s.tasks)
	start := 0
	for i, t := range s.tasks {
		if t == from {
			start = i + 1
		}
	}
	for k := 0; k < n; k++ {
		t := s.tasks[(start+k)%n]
		if t.runnable() {
			cands = append(cands, t)
		}
	}
	if len(cands) == 0 {
		return nil
	}
	if s.mode == 0 {
		return cands[0]
	}
	return cands[int(s.rng.Next()%uint64(len(cands)))]
}

// block makes the current task wait until cond holds, running others meanwhile.
func (s *scheduler) block(cond func() bool) {
	if cond() && s.mode == 0 {
		return
	}
	t := s.cur
	t.cond = cond
	next := s.pick(t)
	if next == nil {
		t.cond = nil
		s.deadlock()
	}
	if next != t {
		s.cur = next
		next.wake <- true
		if !<-t.wake {
			panic(abortSignal{})
		}
	}
	t.cond = nil
	s.cur = t
	if s.failed != nil && t.id == 0 {
		f := s.failed
		s.failed = nil
		panic(f)
	}
}

func (s *scheduler) deadlock() {
	tr := locate(&Trap{Code: "E604", Msg: "deadlock: every task is blocked"})
	if s.cur.id == 0 {
		s.abortOthers()
		panic(tr)
	}
	s.failed = tr
	s.handToRoot()
}

// handToRoot ends the current (non-root) task's turn after a trap: the root wakes and raises it.
func (s *scheduler) handToRoot() {
	root := s.tasks[0]
	s.abortOthers()
	s.cur = root
	root.wake <- true
	panic(abortSignal{})
}

// abortOthers ends every task but the root and the current one.
func (s *scheduler) abortOthers() {
	for _, t := range s.tasks[1:] {
		if !t.done && t != s.cur {
			t.done = true
			t.wake <- false
		}
	}
}

// finish shuts down every task still alive (after the root ends or traps).
func (s *scheduler) finish() {
	for _, t := range s.tasks[1:] {
		if !t.done {
			t.done = true
			t.wake <- false
		}
	}
	s.tasks = s.tasks[:1]
	s.cur = s.tasks[0]
	s.failed = nil
}

func (s *scheduler) yield() {
	if s.mode > 0 {
		s.block(func() bool { return true })
	}
}

// waitFrame is the structured wait: a call returns only when the tasks it spawned have ended,
// waited for in spawn order.
func (s *scheduler) waitFrame(fr *Frame) {
	for _, t := range fr.spawned {
		if !t.done {
			s.block(func() bool { return t.done })
		}
	}
	fr.spawned = nil
}

// Enter starts a call of a function with the task effect: a frame for the tasks it spawns.
func Enter() *Frame {
	fr := &Frame{}
	sched.cur.frames = append(sched.cur.frames, fr)
	return fr
}

// Leave ends such a call: it waits for the tasks the call spawned (D10), before the ens lines.
func Leave(fr *Frame) {
	s := sched
	s.waitFrame(fr)
	t := s.cur
	for i := len(t.frames) - 1; i > 0; i-- {
		if t.frames[i] == fr {
			t.frames = t.frames[:i]
			break
		}
	}
}

// spawn creates a task that runs run when the scheduler picks it; it belongs to the innermost
// frame of the running task.
func spawn(run func()) *task {
	s := sched
	s.used = true
	t := &task{id: len(s.tasks), wake: make(chan bool, 1), frames: []*Frame{{}}}
	s.tasks = append(s.tasks, t)
	fr := s.cur.frames[len(s.cur.frames)-1]
	fr.spawned = append(fr.spawned, t)
	go func() {
		if !<-t.wake {
			return
		}
		defer func() {
			if r := recover(); r != nil {
				switch r := r.(type) {
				case abortSignal:
					return
				case *Trap:
					t.done = true
					s.failed = locate(r)
				default:
					t.done = true
					s.failed = &Trap{Code: "E901", Msg: fmt.Sprintf("internal error in a task: %v", r)}
				}
				defer func() { _ = recover() }()
				s.handToRoot()
			}
		}()
		run()
		s.waitFrame(t.frames[0])
		t.done = true
		next := s.pick(t)
		if next == nil {
			// every other task is blocked: deadlock, raised by the root
			s.failed = &Trap{Code: "E604", Msg: "deadlock: every task is blocked"}
			defer func() { _ = recover() }()
			s.handToRoot()
			return
		}
		s.cur = next
		next.wake <- true
	}()
	s.yield()
	return t
}

// Spawn0 is `spawn f()`.
func Spawn0[R any](f func() R) *Task[R] {
	tk := &Task[R]{}
	tk.t = spawn(func() { tk.result = f() })
	return tk
}

// Spawn1 is `spawn f(a)`; a is already evaluated by the spawner.
func Spawn1[A, R any](f func(A) R, a A) *Task[R] {
	tk := &Task[R]{}
	tk.t = spawn(func() { tk.result = f(a) })
	return tk
}

// Spawn2 is `spawn f(a,b)`.
func Spawn2[A, B, R any](f func(A, B) R, a A, b B) *Task[R] {
	tk := &Task[R]{}
	tk.t = spawn(func() { tk.result = f(a, b) })
	return tk
}

// Spawn3 is `spawn f(a,b,c)`.
func Spawn3[A, B, C, R any](f func(A, B, C) R, a A, b B, c C) *Task[R] {
	tk := &Task[R]{}
	tk.t = spawn(func() { tk.result = f(a, b, c) })
	return tk
}

// Spawn4 is `spawn f(a,b,c,d)`.
func Spawn4[A, B, C, D, R any](f func(A, B, C, D) R, a A, b B, c C, d D) *Task[R] {
	tk := &Task[R]{}
	tk.t = spawn(func() { tk.result = f(a, b, c, d) })
	return tk
}

// Wait is wait(t): it blocks until t ended and gives its result.
func Wait[T any](t *Task[T]) T {
	sched.block(func() bool { return t.t.done })
	return t.result
}

// Chan is a Beak Chan<T>: a FIFO queue with capacity cap (0: unbuffered).
type Chan[T any] struct {
	cap    int
	buf    []T
	closed bool
	sent   int64 // values ever sent
	taken  int64 // values ever received
}

// BeakOpaque gives the text form of a channel.
func (*Chan[T]) BeakOpaque() string { return "<chan>" }

// NewChan is chan(cap).
func NewChan[T any](cap int64) *Chan[T] {
	sched.used = true
	return &Chan[T]{cap: int(cap)}
}

// Send is send(ch, v): it blocks while the channel is full (an unbuffered channel also until a
// receiver took the value); E616 on a closed channel.
func Send[T any](ch *Chan[T], v T) Unit {
	s := sched
	s.yield()
	limit := ch.cap
	if limit == 0 {
		limit = 1
	}
	s.block(func() bool { return ch.closed || len(ch.buf) < limit })
	if ch.closed {
		Fail("E616", "", "send on a closed channel")
	}
	ch.buf = append(ch.buf, v)
	ch.sent++
	if ch.cap == 0 {
		my := ch.sent
		s.block(func() bool { return ch.taken >= my })
	}
	return Unit{}
}

// take receives from a ready channel: Some(v), or None when it is closed and empty.
func (ch *Chan[T]) take() Opt[T] {
	if len(ch.buf) == 0 {
		return None[T]()
	}
	v := ch.buf[0]
	var zero T
	ch.buf[0] = zero
	ch.buf = ch.buf[1:]
	ch.taken++
	return Some(v)
}

// Recv is recv(ch): Some(oldest value), or None once the channel is closed and empty.
func Recv[T any](ch *Chan[T]) Opt[T] {
	s := sched
	s.yield()
	s.block(func() bool { return len(ch.buf) > 0 || ch.closed })
	return ch.take()
}

// Next is one step of `for x in ch`: the next value, false once the channel is closed and empty.
func Next[T any](ch *Chan[T]) (T, bool) {
	o := Recv(ch)
	return o.Value, o.Ok
}

// Close is close(ch); E616 when it is already closed.
func Close[T any](ch *Chan[T]) Unit {
	sched.yield()
	if ch.closed {
		Fail("E616", "", "close of a closed channel")
	}
	ch.closed = true
	return Unit{}
}

// Selectable is a channel a select can receive from (*Chan[T]).
type Selectable interface {
	selReady() bool
	selTake() any
}

func (ch *Chan[T]) selReady() bool { return len(ch.buf) > 0 || ch.closed }
func (ch *Chan[T]) selTake() any   { return ch.take() }

// Select is `select`: the channels of the recv arms in source order (already evaluated). It
// gives the index of the first ready arm and what it received (an Opt[T], as Recv gives), or
// -1 and nil for the else arm when hasElse and no arm is ready; without else it blocks until an
// arm is ready.
func Select(hasElse bool, chans ...Selectable) (int, any) {
	s := sched
	s.used = true
	s.yield()
	ready := func() int {
		for i, ch := range chans {
			if ch.selReady() {
				return i
			}
		}
		return -1
	}
	i := ready()
	if i < 0 && hasElse {
		return -1, nil
	}
	if i < 0 {
		s.block(func() bool { return ready() >= 0 })
		i = ready()
	}
	return i, chans[i].selTake()
}
