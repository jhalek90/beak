package diag

// E3xx effects, E4xx contracts, E5xx ids and edits, E6xx tests and traps, E7xx build, E8xx
// project. None is checked in M1a; the titles follow spec.md section 13.
func init() {
	register(
		Info{Code: "E301", Title: "effect used but not declared", Checked: "M2"},
		Info{Code: "E302", Title: "effect outside the module's needs", Checked: "M2"},
		Info{Code: "E303", Title: "unknown effect", Checked: "M2"},
		Info{Code: "E304", Title: "spawned call exceeds the caller's effects", Checked: "M2"},
		Info{Code: "W305", Title: "declared effect not used", Checked: "M2"},
		Info{Code: "E401", Title: "effectful call in a contract or refinement", Checked: "M2"},
		Info{Code: "E402", Title: "contract is not Bool", Checked: "M2"},
		Info{Code: "E403", Title: "result outside ens", Checked: "M2"},
		Info{Code: "E404", Title: "contract provably false", Checked: "M2"},
		Info{Code: "E501", Title: "stale checksum", Checked: "M1b"},
		Info{Code: "E502", Title: "unknown id", Checked: "M1b"},
		Info{Code: "E503", Title: "merge conflict on a node", Checked: "M7"},
		Info{Code: "E504", Title: "edit result does not parse", Checked: "M7"},
		Info{Code: "E505", Title: "sidecar missing or corrupt", Checked: "M1b"},
		Info{Code: "E506", Title: "op not valid for this node kind", Checked: "M7"},
		Info{Code: "W508", Title: "ids lost in sync", Checked: "M1b"},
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
		Info{Code: "E701", Title: "target toolchain missing", Checked: "M4"},
		Info{Code: "E702", Title: "dist/ out of date", Checked: "M4"},
		Info{Code: "E703", Title: "file in dist/ edited by hand", Checked: "M4"},
		Info{Code: "E704", Title: "target test failed under --verify", Checked: "M4"},
		Info{Code: "E801", Title: "module name differs from file name", Checked: "M2"},
		Info{Code: "E802", Title: "invalid beak.toml", Checked: "M2"},
		Info{Code: "E803", Title: "import cycle", Checked: "M2"},
		Info{Code: "E804", Title: "unknown module in use", Checked: "M2"},
	)
}
