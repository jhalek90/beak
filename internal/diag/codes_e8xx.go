package diag

// E8xx: project (spec.md section 13). E801, E803 and E804 are checked since M2a by beak check;
// E802 arrives with the commands that read beak.toml.
func init() {
	register(
		Info{Code: "E801", Title: "module name differs from file name", Checked: "M2a",
			Explain: "A module's name must equal its file name without .beak, so 'use name' can find it.",
			Wrong:   "-- in src/orders.beak\nmodule order",
			Right:   "-- in src/orders.beak\nmodule orders"},
		Info{Code: "E802", Title: "invalid beak.toml", Checked: "M3",
			Explain: "beak.toml does not parse, or a value is wrong: an unknown target, a missing name, a language version this toolchain does not know.",
			Wrong:   "[project]\ntargets = [\"rust\"]",
			Right:   "[project]\ntargets = [\"go\", \"python\"]"},
		Info{Code: "E803", Title: "import cycle", Checked: "M2a",
			Explain: "Modules may not use each other in a cycle (a uses b, b uses a, or a module using itself). Move the shared definitions into a third module both use.",
			Wrong:   "module a ... use b\nmodule b ... use a",
			Right:   "module a ... use common\nmodule b ... use common"},
		Info{Code: "E804", Title: "unknown module in use", Checked: "M2a",
			Explain: "'use name' needs a file name.beak in the same directory (or among the files checked). Prelude modules (json http db clock random env fs log) need no use line.",
			Wrong:   "use json",
			Right:   "-- no use line: json.decode(s) works as is"},
	)
}
