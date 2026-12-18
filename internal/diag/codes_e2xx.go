package diag

// E2xx: names and types (checked from M2). E202 is also reported by the parser when a value 'if'
// has no 'else'.
func init() {
	register(
		Info{Code: "E201", Title: "unknown name", Checked: "M2"},
		Info{Code: "E202", Title: "type mismatch", Checked: "M2",
			Explain: "From M1a the parser reports this for an 'if' used as a value (right of let, var, '=', return, given or expect) without an 'else': the value would be missing on one path. The type checker (M2) reports the other mismatches.",
			Wrong:   "let x=if ok\n  1",
			Right:   "let x=if ok\n  1\nelse\n  0"},
		Info{Code: "E203", Title: "refinement on the wrong type", Checked: "M2"},
		Info{Code: "E204", Title: "literal violates a refinement", Checked: "M2"},
		Info{Code: "E205", Title: "missing field", Checked: "M2"},
		Info{Code: "E206", Title: "unknown field", Checked: "M2"},
		Info{Code: "E207", Title: "duplicate definition", Checked: "M2"},
		Info{Code: "E208", Title: "type cannot be inferred (add a typed let)", Checked: "M2"},
		Info{Code: "E209", Title: "wrong argument count", Checked: "M2"},
		Info{Code: "E210", Title: "unused value", Checked: "M2"},
		Info{Code: "E211", Title: "match not exhaustive", Checked: "M2"},
		Info{Code: "E212", Title: "'?' in a function of another family", Checked: "M2"},
		Info{Code: "E213", Title: "ambiguous case name", Checked: "M2"},
		Info{Code: "E214", Title: "lambda or spawn refers to a var", Checked: "M2"},
		Info{Code: "E215", Title: "table header or row mismatch", Checked: "M2"},
		Info{Code: "E216", Title: "table outside an example or spec", Checked: "M2"},
		Info{Code: "E217", Title: "assignment to a let or parameter", Checked: "M2"},
		Info{Code: "E218", Title: "no equality or order for this type", Checked: "M2"},
		Info{Code: "E219", Title: "no generator for a spec parameter", Checked: "M2"},
		Info{Code: "E220", Title: "missing intent", Checked: "M2"},
	)
}
