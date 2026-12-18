package interp

import (
	"github.com/jhalek90/beak/internal/ast"
)

// The task scheduler (spec.md section 9, docs/semantics.md section 6). Each Beak task runs on its
// own goroutine, but only one runs at a time: control passes explicitly, so a run is
// deterministic. A task runs until it blocks (send on a full channel, recv on an empty open one,
// wait on an unfinished task, select with no ready arm and no else, the structured wait at a
// function's return) or ends. Then the scheduler picks the next task:
//
//   - schedule 0: the first runnable task after the current one in creation order, wrapping
//     around (round robin);
//   - schedule k > 0: a task drawn from the runnable ones by a SplitMix64 generator seeded with k,
//     and every task operation (spawn, send, recv, close, wait, select) also yields.
//
// When no task can run and some are blocked, the run traps with E604 (deadlock).

// Task is a running or finished task.
type Task struct {
	id     int
	wake   chan bool // true: go on; false: the run is over, unwind
	done   bool
	result Value
	cond   func() bool // nil while runnable; else the task blocks until it holds
	line   ast.Node
	frames []*callFrame
}

// callFrame tracks the tasks a function call spawned, for the structured wait.
type callFrame struct{ spawned []*Task }

// Chan is a FIFO channel.
type Chan struct {
	cap    int
	buf    []Value
	closed bool
	sent   int64 // values ever sent
	taken  int64 // values ever received
}

type abortSignal struct{}

type sched struct {
	in     *Interp
	tasks  []*Task
	cur    *Task
	mode   int
	rng    *splitMix
	used   bool  // a task or channel was made: the run depends on the schedule
	failed *Trap // a trap in a task, delivered to the root
}

func newSched(in *Interp, mode int) *sched {
	s := &sched{in: in, mode: mode}
	if mode > 0 {
		s.rng = newSplitMix(uint64(mode))
	}
	root := &Task{id: 0, wake: make(chan bool, 1), frames: []*callFrame{{}}}
	s.tasks = []*Task{root}
	s.cur = root
	return s
}

// runnable reports whether t can go on now.
func (t *Task) runnable() bool { return !t.done && (t.cond == nil || t.cond()) }

// pick chooses the next task to run after from (from may be blocked, runnable or done).
func (s *sched) pick(from *Task) *Task {
	var cands []*Task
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
	return cands[int(s.rng.next()%uint64(len(cands)))]
}

// block makes the current task wait until cond holds, running others meanwhile.
func (s *sched) block(cond func() bool, n ast.Node, e *env) {
	if cond() && s.mode == 0 {
		return
	}
	t := s.cur
	t.cond = cond
	next := s.pick(t)
	if next == nil {
		t.cond = nil
		s.deadlock(n, e)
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

func (s *sched) deadlock(n ast.Node, e *env) {
	tr := s.in.trap("E604", n, e, "deadlock: every task is blocked")
	if s.cur.id == 0 {
		s.abortOthers()
		panic(tr)
	}
	s.failed = tr
	s.handToRoot()
}

// handToRoot ends the current (non-root) task's turn after a trap: the root wakes and raises it.
func (s *sched) handToRoot() {
	root := s.tasks[0]
	s.abortOthers()
	s.cur = root
	root.wake <- true
	panic(abortSignal{})
}

// abortOthers ends every task but the root and the current one.
func (s *sched) abortOthers() {
	for _, t := range s.tasks[1:] {
		if !t.done && t != s.cur {
			t.done = true
			t.wake <- false
		}
	}
}

// finish shuts down every task still alive (after the root ends or traps).
func (s *sched) finish() {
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

func (s *sched) yield(n ast.Node, e *env) {
	if s.mode > 0 {
		s.block(func() bool { return true }, n, e)
	}
}

// ---- interpreter side ----

func (in *Interp) spawn(x *ast.Spawn, e *env) Value {
	s := in.sched
	s.used = true
	call, ok := x.Call.(*ast.Call)
	var run func() Value
	if ok {
		// arguments are evaluated by the spawner, before the task starts
		var fn Value
		qual, name := "", ""
		switch f := call.Fn.(type) {
		case *ast.Ident:
			if _, local := e.lookup(f.Name); !local {
				name = f.Name
			}
		case *ast.Selector:
			if id, ok := f.X.(*ast.Ident); ok && in.isModuleName(id.Name, e) {
				qual, name = id.Name, f.Name
			}
		}
		if name == "" {
			fn = in.eval(call.Fn, e)
		}
		args := in.evalArgs(call.Args, e)
		run = func() Value {
			if name != "" {
				return in.callNamed(qual, name, args, call, e)
			}
			return in.callValue(fn, args, call, e)
		}
	} else {
		v := x.Call
		run = func() Value { return in.eval(v, e) }
	}
	t := &Task{id: len(s.tasks), wake: make(chan bool, 1), frames: []*callFrame{{}}, line: s.cur.line}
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
					s.failed = r
					defer func() { _ = recover() }()
					s.handToRoot()
				default:
					t.done = true
					s.failed = in.trap("E901", x, e, "internal error in a task: %v", r)
					defer func() { _ = recover() }()
					s.handToRoot()
				}
			}
		}()
		t.result = run()
		in.waitFrame(t.frames[0], x, e)
		t.done = true
		next := s.pick(t)
		if next == nil {
			// every other task is blocked: deadlock, raised by the root
			s.failed = in.trap("E604", x, e, "deadlock: every task is blocked")
			defer func() { _ = recover() }()
			s.handToRoot()
			return
		}
		s.cur = next
		next.wake <- true
	}()
	s.yield(x, e)
	return t
}

// waitFrame is the structured wait: a call returns only when the tasks it spawned have ended.
func (in *Interp) waitFrame(fr *callFrame, n ast.Node, e *env) {
	for _, t := range fr.spawned {
		t := t
		if !t.done {
			in.sched.block(func() bool { return t.done }, n, e)
		}
	}
	fr.spawned = nil
}

func (in *Interp) wait(t *Task, n ast.Node, e *env) Value {
	in.sched.block(func() bool { return t.done }, n, e)
	return t.result
}

func (in *Interp) newChan(c int64) *Chan {
	in.sched.used = true
	return &Chan{cap: int(c)}
}

func (in *Interp) send(ch *Chan, v Value, n ast.Node, e *env) {
	s := in.sched
	s.yield(n, e)
	limit := ch.cap
	if limit == 0 {
		limit = 1
	}
	s.block(func() bool { return ch.closed || len(ch.buf) < limit }, n, e)
	if ch.closed {
		in.fail("E616", n, e, "send on a closed channel")
	}
	ch.buf = append(ch.buf, v)
	ch.sent++
	if ch.cap == 0 {
		// unbuffered: wait until a receiver has taken the value
		my := ch.sent
		s.block(func() bool { return ch.taken >= my }, n, e)
	}
}

func (in *Interp) recv(ch *Chan, n ast.Node, e *env) Value {
	s := in.sched
	s.yield(n, e)
	s.block(func() bool { return len(ch.buf) > 0 || ch.closed }, n, e)
	return in.take(ch)
}

// take receives from a ready channel: Some(v), or None when it is closed and empty.
func (in *Interp) take(ch *Chan) Value {
	if len(ch.buf) == 0 {
		return noneV()
	}
	v := ch.buf[0]
	ch.buf = ch.buf[1:]
	ch.taken++
	return someV(v)
}

func (in *Interp) closeChan(ch *Chan, n ast.Node, e *env) {
	in.sched.yield(n, e)
	if ch.closed {
		in.fail("E616", n, e, "close of a closed channel")
	}
	ch.closed = true
}

func (in *Interp) selectStmt(s *ast.Select, e *env) (Value, ctrl) {
	in.sched.used = true
	in.sched.yield(s, e)
	chans := make([]*Chan, len(s.Arms))
	var elseArm *ast.SelArm
	for i, a := range s.Arms {
		if a.Else {
			elseArm = a
			continue
		}
		chans[i] = in.eval(a.Chan, e).(*Chan)
	}
	ready := func() int {
		for i, ch := range chans {
			if ch != nil && (len(ch.buf) > 0 || ch.closed) {
				return i
			}
		}
		return -1
	}
	i := ready()
	if i < 0 && elseArm != nil {
		return in.armBody(elseArm, e)
	}
	if i < 0 {
		in.sched.block(func() bool { return ready() >= 0 }, s, e)
		i = ready()
	}
	a := s.Arms[i]
	ae := e.child()
	ae.bind(a.Name, in.take(chans[i]))
	return in.armBody(a, ae)
}

func (in *Interp) armBody(a *ast.SelArm, e *env) (Value, ctrl) {
	in.setLine(a)
	if a.Body != nil {
		return in.block(a.Body, e)
	}
	return in.eval(a.Value, e), cNone
}
