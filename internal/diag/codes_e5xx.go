package diag

// E5xx: ids and edits (spec.md section 13). Not checked in M1a; `beak explain` names the milestone that will.
func init() {
	register(
		Info{Code: "E501", Title: "stale checksum", Checked: "M1b"},
		Info{Code: "E502", Title: "unknown id", Checked: "M1b"},
		Info{Code: "E503", Title: "merge conflict on a node", Checked: "M7"},
		Info{Code: "E504", Title: "edit result does not parse", Checked: "M7"},
		Info{Code: "E505", Title: "sidecar missing or corrupt", Checked: "M1b"},
		Info{Code: "E506", Title: "op not valid for this node kind", Checked: "M7"},
		Info{Code: "W508", Title: "ids lost in sync", Checked: "M1b"},
	)
}
