package diag

// E3xx and W305: effects (spec.md section 8, docs/effects.md), checked since M2b by
// internal/types.
func init() {
	register(
		Info{Code: "E301", Title: "effect used but not declared", Checked: "M2b",
			Explain: "The signature is the source of truth for effects: a body may use only the effects its signature declares after the return type. Using an effect means calling a prelude or user function that has it, calling a function value whose Fn type has it, or (for task) spawn, select, a channel operation or a for over a channel. A lambda's effects count for the function it is written in. The fix rewrites the signature with the missing effect. E301 is also reported, without a fix, when a function value with effects goes where its Fn type does not allow them (a lambda passed to a parameter typed Fn(Str)->Bool).",
			Wrong:   "fn now_ms()->Int\n  intent \"The time\"\n  clock.now()",
			Right:   "fn now_ms()->Int!{clock}\n  intent \"The time\"\n  clock.now()"},
		Info{Code: "E302", Title: "effect outside the module's needs", Checked: "M2b",
			Explain: "A module's needs line is an optional cap: no function of the module may declare an effect outside it, and 'needs none' means every function is pure. Widen the needs line on purpose, or move the effectful function to another module. Without a needs line the module's effects are inferred (beak show --effects).",
			Wrong:   "module report\n  intent \"Pure reports\"\n  needs none\n\nfn now_ms()->Int!{clock}\n  intent \"The time\"\n  clock.now()",
			Right:   "module report\n  intent \"Reports with a clock\"\n  needs clock\n\nfn now_ms()->Int!{clock}\n  intent \"The time\"\n  clock.now()"},
		Info{Code: "E303", Title: "unknown effect", Checked: "M2b",
			Explain: "The v1 effects are fs (fs.read, fs.write), db (db.read, db.write), http, clock, random, env, log and task. A parent covers its children. The fix corrects a likely typo.",
			Wrong:   "fn f()->Int!{time}",
			Right:   "fn f()->Int!{clock}"},
		Info{Code: "E304", Title: "spawned call exceeds the caller's effects", Checked: "M2b",
			Explain: "A spawned call runs as a task of the spawning function, so its effects must be within that function's declared effects (and spawn itself needs task). The fix adds the missing effects to the spawning function's signature.",
			Wrong:   "fn store_async(r:Row)->Result<Unit,Str>!{task}\n  intent \"Store in a task\"\n  wait(spawn store(r))",
			Right:   "fn store_async(r:Row)->Result<Unit,Str>!{task,db.write}\n  intent \"Store in a task\"\n  wait(spawn store(r))"},
		Info{Code: "W305", Title: "declared effect not used", Checked: "M2b",
			Explain: "The signature declares an effect the body never uses, so callers must declare it too for nothing. A declared parent (db) counts as used when the body uses one of its children. Effects used only in req or ens lines do not count (contracts must be pure, E401). The fix removes the unused effects.",
			Wrong:   "fn add(a:Int,b:Int)->Int!{log}\n  intent \"Sum\"\n  a+b",
			Right:   "fn add(a:Int,b:Int)->Int\n  intent \"Sum\"\n  a+b"},
	)
}
