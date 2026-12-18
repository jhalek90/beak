package diag

// E7xx: build and emitters (spec.md sections 12 and 15). Reported by beak build from M4 on.
func init() {
	register(
		Info{Code: "E701", Title: "target toolchain missing", Checked: "M4",
			Explain: "beak build --verify runs the generated tests with the target's own toolchain (go, python, dotnet), and it is not installed or not on PATH. Install it, or build without --verify.",
			Wrong:   "beak build --target go --verify   (no go on PATH)",
			Right:   "beak build --target go"},
		Info{Code: "E702", Title: "dist/ out of date", Checked: "M4",
			Explain: "beak build --check found that dist/ differs from what the sources generate. Run beak build and commit dist/ with the sources.",
			Wrong:   "beak build --check   (after changing src/)",
			Right:   "beak build"},
		Info{Code: "E703", Title: "file in dist/ edited by hand", Checked: "M4",
			Explain: "Generated files start with a DO NOT EDIT header and are rewritten on every build. Change the Beak source instead and rebuild.",
			Wrong:   "editing dist/go/orders.go",
			Right:   "editing src/orders.beak, then beak build"},
		Info{Code: "E704", Title: "target test failed under --verify", Checked: "M4",
			Explain: "An example or spec passed on the reference interpreter but failed as a generated target test: an emitter bug. Report it with the file and the target.",
			Wrong:   "beak build --verify   (a Python test fails)",
			Right:   "report the emitter bug with the failing example"},
	)
}
