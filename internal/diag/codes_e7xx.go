package diag

// E7xx: build and emitters (spec.md section 13). Not checked in M1a; `beak explain` names the milestone that will.
func init() {
	register(
		Info{Code: "E701", Title: "target toolchain missing", Checked: "M4"},
		Info{Code: "E702", Title: "dist/ out of date", Checked: "M4"},
		Info{Code: "E703", Title: "file in dist/ edited by hand", Checked: "M4"},
		Info{Code: "E704", Title: "target test failed under --verify", Checked: "M4"},
	)
}
