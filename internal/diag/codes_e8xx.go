package diag

// E8xx: project (spec.md section 13). Not checked in M1a; `beak explain` names the milestone that will.
func init() {
	register(
		Info{Code: "E801", Title: "module name differs from file name", Checked: "M2"},
		Info{Code: "E802", Title: "invalid beak.toml", Checked: "M2"},
		Info{Code: "E803", Title: "import cycle", Checked: "M2"},
		Info{Code: "E804", Title: "unknown module in use", Checked: "M2"},
	)
}
