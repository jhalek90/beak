package diag

// E4xx: contracts (spec.md section 13). Not checked in M1a; `beak explain` names the milestone that will.
func init() {
	register(
		Info{Code: "E401", Title: "effectful call in a contract or refinement", Checked: "M2"},
		Info{Code: "E402", Title: "contract is not Bool", Checked: "M2"},
		Info{Code: "E403", Title: "result outside ens", Checked: "M2"},
		Info{Code: "E404", Title: "contract provably false", Checked: "M2"},
	)
}
