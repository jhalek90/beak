package diag

// E9xx: internal errors.
func init() {
	register(
		Info{Code: "E901", Title: "internal error", Checked: "M1a",
			Explain: "Beak itself failed (a bug), not your program. Please report it with the input file; the exit code is 5.",
			Wrong:   "E901 src/plan.beak:1:1 internal error in the type checker: ...",
			Right:   "report it with src/plan.beak; nothing in the program needs to change"},
	)
}
