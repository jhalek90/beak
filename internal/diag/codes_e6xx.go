package diag

// E6xx: tests and traps (spec.md section 13). Not checked in M1a; `beak explain` names the milestone that will.
func init() {
	register(
		Info{Code: "E601", Title: "expect failed", Checked: "M3"},
		Info{Code: "E603", Title: "spec counterexample", Checked: "M3"},
		Info{Code: "E604", Title: "deadlock", Checked: "M3"},
		Info{Code: "E606", Title: "result depends on scheduling", Checked: "M3"},
		Info{Code: "E611", Title: "overflow", Checked: "M3"},
		Info{Code: "E612", Title: "division by zero", Checked: "M3"},
		Info{Code: "E613", Title: "req failed", Checked: "M3"},
		Info{Code: "E614", Title: "ens failed", Checked: "M3"},
		Info{Code: "E615", Title: "refinement check failed", Checked: "M3"},
		Info{Code: "E616", Title: "closed channel", Checked: "M3"},
		Info{Code: "E617", Title: "conversion out of range", Checked: "M3"},
	)
}
