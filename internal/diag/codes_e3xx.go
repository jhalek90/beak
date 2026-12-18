package diag

// E3xx: effects (spec.md section 13). Not checked in M1a; `beak explain` names the milestone that will.
func init() {
	register(
		Info{Code: "E301", Title: "effect used but not declared", Checked: "M2b"},
		Info{Code: "E302", Title: "effect outside the module's needs", Checked: "M2b"},
		Info{Code: "E303", Title: "unknown effect", Checked: "M2b"},
		Info{Code: "E304", Title: "spawned call exceeds the caller's effects", Checked: "M2b"},
		Info{Code: "W305", Title: "declared effect not used", Checked: "M2b"},
	)
}
