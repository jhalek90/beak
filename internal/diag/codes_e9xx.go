package diag

// E9xx: internal errors.
func init() {
	register(
		Info{Code: "E901", Title: "internal error", Checked: "M1a",
			Explain: "Beak itself failed (a bug), not your program. Please report it with the input file; the exit code is 5."},
	)
}
