package beakrt

import (
	"strings"
	"testing"
)

// worker sends n values on ch, as a Beak task would.
func sendAll(ch *Chan[int64], from, n int64) Unit {
	for i := from; i < from+n; i++ {
		Send(ch, i)
	}
	return Unit{}
}

func TestFanInOrderSchedule0(t *testing.T) {
	var got []int64
	tr, used := runRoot(0, Fakes(), func() {
		ch := NewChan[int64](0)
		Spawn3(sendAll, ch, 0, 2)
		Spawn3(sendAll, ch, 10, 2)
		for k := 0; k < 4; k++ {
			got = append(got, Recv(ch).Value)
		}
	})
	if tr != nil || !used {
		t.Fatalf("trap %v used %v", tr, used)
	}
	// round robin: the first task sends 0, the second 10, ...
	want := []int64{0, 1, 10, 11} // as the interpreter: an unbuffered send waits for its receiver
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestDeadlock(t *testing.T) {
	tr, _ := runRoot(0, Fakes(), func() {
		ch := NewChan[int64](0)
		Recv(ch)
	})
	if tr == nil || tr.Code != "E604" {
		t.Fatalf("want E604, got %v", tr)
	}
	// a task that blocks forever while the root waits for it
	tr, _ = runRoot(0, Fakes(), func() {
		ch := NewChan[int64](0)
		Spawn1(func(c *Chan[int64]) Unit { Recv(c); return Unit{} }, ch)
	})
	if tr == nil || tr.Code != "E604" {
		t.Fatalf("want E604 from the structured wait, got %v", tr)
	}
}

func TestClosedChannel(t *testing.T) {
	tr, _ := runRoot(0, Fakes(), func() {
		ch := NewChan[int64](1)
		Close(ch)
		Close(ch)
	})
	if tr == nil || tr.Code != "E616" {
		t.Fatalf("want E616, got %v", tr)
	}
	tr, _ = runRoot(0, Fakes(), func() {
		ch := NewChan[int64](2)
		Send(ch, 1)
		Close(ch)
		if o := Recv(ch); !o.Ok || o.Value != 1 {
			panic("want Some(1)")
		}
		if o := Recv(ch); o.Ok {
			panic("want None")
		}
		Send(ch, 2)
	})
	if tr == nil || tr.Code != "E616" {
		t.Fatalf("want E616 on send, got %v", tr)
	}
}

func TestTrapInTaskEndsRun(t *testing.T) {
	tr, _ := runRoot(0, Fakes(), func() {
		tk := Spawn0(func() int64 { return DivInt(1, 0) })
		Wait(tk)
		panic("not reached")
	})
	if tr == nil || tr.Code != "E612" {
		t.Fatalf("want E612, got %v", tr)
	}
}

func TestStructuredWait(t *testing.T) {
	var log []string
	tr, _ := runRoot(0, Fakes(), func() {
		f := func() Unit {
			fr := Enter()
			Spawn0(func() Unit { log = append(log, "task"); return Unit{} })
			log = append(log, "body")
			Leave(fr)
			log = append(log, "after")
			return Unit{}
		}
		f()
	})
	if tr != nil || strings.Join(log, ",") != "body,task,after" {
		t.Fatalf("trap %v log %v", tr, log)
	}
}

func TestWaitAndSelect(t *testing.T) {
	tr, _ := runRoot(0, Fakes(), func() {
		a := NewChan[int64](1)
		b := NewChan[string](1)
		if i, _ := Select(true, a, b); i != -1 {
			panic("want else")
		}
		Send(b, "x")
		Send(a, 7)
		i, v := Select(false, a, b)
		if i != 0 || v.(Opt[int64]).Value != 7 {
			panic("want arm 0 with 7")
		}
		tk := Spawn0(func() int64 { return 42 })
		if Wait(tk) != 42 {
			panic("want 42")
		}
	})
	if tr != nil {
		t.Fatal(tr)
	}
}

// racer gives a result that depends on the schedule.
func racer(t *T) {
	ch := NewChan[int64](8)
	for i := int64(1); i <= 6; i++ {
		Spawn2(func(c *Chan[int64], v int64) Unit { Send(c, v); return Unit{} }, ch, i)
	}
	got := ""
	for i := 0; i < 6; i++ {
		got += Text(Recv(ch).Value)
	}
	t.ExpectEq(got, "123456", "order==\"123456\"", "")
}

func TestExampleOutcomes(t *testing.T) {
	pass := Test{Kind: "example", Name: "p", Run: func(t *T) { t.Expect(true, "true", "") }}
	if o := Run(pass); o.Code != "pass" {
		t.Fatalf("pass: %+v", o)
	}
	fail := Test{Kind: "example", Name: "f", Run: func(t *T) {
		t.ExpectEq(int64(1), int64(2), "1==2", "3:3")
		t.Expect(true, "true", "")
		AddInt(1<<62, 1<<62)
	}}
	if o := Run(fail); o.Code != "E601" || len(o.Detail) != 2 {
		t.Fatalf("E601 first, then the trap: %+v", o)
	}
	trap := Test{Kind: "example", Name: "t", Run: func(t *T) { AddInt(1<<62, 1<<62) }}
	if o := Run(trap); o.Code != "E611" {
		t.Fatalf("E611: %+v", o)
	}
	if o := Run(Test{Kind: "example", Name: "r", Run: racer}); o.Code != "E606" {
		t.Fatalf("E606: %+v", o)
	}
}

func TestDeterministicSchedules(t *testing.T) {
	order := func(mode int) string {
		var b strings.Builder
		_, _ = runRoot(mode, Fakes(), func() {
			ch := NewChan[int64](0)
			for i := int64(0); i < 4; i++ {
				Spawn3(sendAll, ch, i*10, 3)
			}
			for k := 0; k < 12; k++ {
				b.WriteString(Text(Recv(ch).Value) + " ")
			}
		})
		return b.String()
	}
	for mode := 0; mode < 3; mode++ {
		if a, b := order(mode), order(mode); a != b {
			t.Fatalf("schedule %d differs between runs: %q vs %q", mode, a, b)
		}
	}
	if order(1) == order(0) && order(2) == order(0) {
		t.Fatalf("schedules 1 and 2 never change the order")
	}
}

func TestSpecOutcome(t *testing.T) {
	spec := Test{Kind: "spec", Name: "s", Names: []string{"n"}, Seed: 7,
		Cases: [][]string{{"1"}, {"5"}, {"20"}},
		Spec: func(t *T, args []string) {
			n := Decode[int64](TInt, args[0])
			t.Expect(n < 10, "n<10", "")
		}}
	o := Run(spec)
	if o.Line() != "E603 E601|n=20" {
		t.Fatalf("got %q", o.Line())
	}
	spec.Cases = spec.Cases[:2]
	if o := Run(spec); o.Code != "pass" {
		t.Fatalf("got %+v", o)
	}
	spec.Fail = "cannot generate n"
	if o := Run(spec); o.Line() != "E603" {
		t.Fatalf("got %+v", o)
	}
}

func TestFakesAndInstall(t *testing.T) {
	tr, _ := runRoot(0, Fakes(), func() {
		if ClockNow() != 0 || RandomInt(5, 5) != 5 {
			panic("default clock and random")
		}
		if r := RandomInt(0, 1<<62); r != int64(0xe220a8397b1dcdaf%(1<<62)) {
			panic("SplitMix64 seed 0")
		}
		InstallFake("clock", FixedClock(100))
		if ClockNow() != 100 {
			panic("fixed_clock")
		}
		InstallFake("db", Memdb(MapOf(Entry[string, []string]{Key: "t", Value: []string{"k"}})))
		if !DbHas("t", "k").Value || DbGet[int64]("t", "k").Ok {
			panic("memdb listed key")
		}
		DbInsert("t", "k", int64(3))
		if g := DbGet[int64]("t", "k"); !g.Ok || g.Value.Value != 3 {
			panic("insert then get")
		}
		if FsRead("x").Ok || EnvGet("HOME").Ok || HttpGet("http://example.invalid").Ok {
			panic("fs, env, http fakes")
		}
		InstallFake("fs", MemFs(MapOf(Entry[string, string]{Key: "a", Value: "b"})))
		if FsRead("a").Value != "b" {
			panic("mem_fs")
		}
		LogInfo("hello")
		if len(LogLines()) != 1 {
			panic("log capture")
		}
	})
	if tr != nil {
		t.Fatal(tr)
	}
}

func TestSourceMapLocates(t *testing.T) {
	SourceMap("beakrt/sched_test.go", "x.beak", "1=1:1")
	defer func() {
		srcMu.Lock()
		delete(srcFiles, "beakrt/sched_test.go")
		srcMu.Unlock()
	}()
	tr, _ := runRoot(0, Fakes(), func() { DivInt(1, 0) })
	if tr == nil || !strings.HasPrefix(tr.At, "x.beak:1:1") {
		t.Fatalf("want a located trap, got %v", tr)
	}
}
