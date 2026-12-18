package diag

// E4xx: contracts (spec.md section 10.1). E402 and E403 are checked since M2a (the type checker
// types contracts); E401 and E404 since M2b.
func init() {
	register(
		Info{Code: "E401", Title: "effectful call in a contract or refinement", Checked: "M2b",
			Explain: "req and ens lines, refinement predicates and spec generators must be pure: they run on every call and in every target, so they may not read a database, the clock or anything else with an effect. Refinement predicates are pure by construction (literals only) and spec generators are built in, so in v1 E401 comes from req and ens lines, lambdas inside them included. Check the condition in the body and return an error value instead.",
			Wrong:   "fn load(k:Str)->Result<Row,Str>!{db.read}\n  intent \"Load a known row\"\n  req unwrap_or(db.has(\"rows\",k),false)\n  ...",
			Right:   "fn load(k:Str)->Result<Row,Str>!{db.read}\n  intent \"Load a known row\"\n  req len(k)>0\n  ..."},
		Info{Code: "E402", Title: "contract is not Bool", Checked: "M2a",
			Explain: "A req or ens line is a condition: its expression must have type Bool.",
			Wrong:   "req n",
			Right:   "req n>0"},
		Info{Code: "E403", Title: "result outside ens", Checked: "M2a",
			Explain: "result names the return value, so it exists only in ens lines (for a function returning Opt or Result, the Some or Ok value). Elsewhere, bind the value with let. result, req and ens are reserved words: they cannot name a binding.",
			Wrong:   "fn f()->Int\n  intent \"One\"\n  result",
			Right:   "fn f()->Int\n  intent \"One\"\n  ens result==1\n  1"},
		Info{Code: "E404", Title: "contract provably false", Checked: "M2b",
			Explain: "Simple constant analysis shows the contract can never hold, so every call would trap (E613 for req, E614 for ens). The checker decides only the obvious cases: false, comparisons of constants, a refined value (a parameter, result, len(...)) compared with a constant its refinement rules out, and not, and, or of those. There is no theorem prover: other contracts are checked at run time.",
			Wrong:   "fn f(n:Int{>=1})->Int\n  intent \"Positive\"\n  req n<0\n  n",
			Right:   "fn f(n:Int{>=1})->Int\n  intent \"Positive\"\n  req n<1_000\n  n"},
	)
}
