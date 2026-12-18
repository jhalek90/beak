package diag

// E4xx: contracts (spec.md section 13). E402 and E403 are checked since M2a (the type checker
// types contracts); E401 and E404 arrive with the effect and contract rules (M2b).
func init() {
	register(
		Info{Code: "E401", Title: "effectful call in a contract or refinement", Checked: "M2b"},
		Info{Code: "E402", Title: "contract is not Bool", Checked: "M2a",
			Explain: "A req or ens line is a condition: its expression must have type Bool.",
			Wrong:   "req n",
			Right:   "req n>0"},
		Info{Code: "E403", Title: "result outside ens", Checked: "M2a",
			Explain: "result names the return value, so it exists only in ens lines (for a function returning Opt or Result, the Some or Ok value). Elsewhere, bind the value with let.",
			Wrong:   "fn f()->Int\n  intent \"One\"\n  result",
			Right:   "fn f()->Int\n  intent \"One\"\n  ens result==1\n  1"},
		Info{Code: "E404", Title: "contract provably false", Checked: "M2b"},
	)
}
