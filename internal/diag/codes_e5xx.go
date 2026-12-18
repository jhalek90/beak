package diag

// E5xx: ids and edits (spec.md sections 5 and 13). E501, E502, E505, W508 and W509 are checked since
// M1b (beak check, show, sync, fmt); the others arrive with beak edit and beak merge (M7).
func init() {
	register(
		Info{Code: "E501", Title: "stale checksum", Checked: "M1b",
			Explain: "The file changed since its ids were last synced, or an edit names a checksum ('sum') that is not the file's current one. Ids shown for an older text may point at the wrong nodes, so nothing is shown or changed. Run 'beak sync' (after a direct text edit) or 'beak show --ids' again, and use the new sum.",
			Wrong:   "beak show --ids src/plan.beak   (after editing the text by hand)",
			Right:   "beak sync src/plan.beak\nbeak show --ids src/plan.beak"},
		Info{Code: "E502", Title: "unknown id", Checked: "M1b",
			Explain: "No node of the file has this id. Ids are per file and never reused: a deleted node's id stays retired. Look the id up again with 'beak show --ids FILE'.",
			Wrong:   "beak show src/plan.beak --node zz",
			Right:   "beak show src/plan.beak --node 1k"},
		Info{Code: "E503", Title: "merge conflict on a node", Checked: "M7",
			Explain: "Two sides of a merge changed the same node (the same id). beak merge keeps OURS for that node and lists the conflict; edit the node by id to settle it. Beak text never holds conflict markers.",
			Wrong:   "ours: let n=len(xs) #7\ntheirs: let n=count(xs,0) #7",
			Right:   "beak edit with one replace of #7 that keeps the intended line"},
		Info{Code: "E504", Title: "edit result does not parse", Checked: "M1b",
			Explain: "An edit's text, or the file after the edit, has a syntax error. The whole batch is rejected and nothing is written. Send text in canonical form at indentation 0.",
			Wrong:   "{\"op\":\"replace\",\"id\":\"7\",\"text\":\"let n=len(xs\"}",
			Right:   "{\"op\":\"replace\",\"id\":\"7\",\"text\":\"let n=len(xs)\"}"},
		Info{Code: "E505", Title: "sidecar missing or corrupt", Checked: "M1b",
			Explain: "The id sidecar .beak/ids/<file>.ids is missing, cannot be read or does not fit the file (bad header or rows, duplicate ids or paths). Never edit it by hand. A missing sidecar is made by 'beak sync'; a corrupt one can be deleted and rebuilt with 'beak sync', which gives every node a fresh id.",
			Wrong:   "beak show --ids src/new_module.beak   (never synced)",
			Right:   "beak sync src/new_module.beak"},
		Info{Code: "E506", Title: "op not valid for this node kind", Checked: "M1b",
			Explain: "An edit op does not fit the node: deleting the module header, an op on an inline node that shares its line (a case of a one-line enum, an inline match arm: replace its line's node instead), two ops touching overlapping lines; from M7 also 'append' on a node without a block or 'rename' on a statement that binds no name.",
			Wrong:   "{\"op\":\"replace\",\"id\":\"3\",\"text\":\"Packed\"}   (#3 is a case of enum Step=Placed|Packed)",
			Right:   "{\"op\":\"replace\",\"id\":\"2\",\"text\":\"enum Step=Placed|Packed|Shipped\"}"},
		Info{Code: "W508", Title: "ids lost in sync", Checked: "M1b",
			Explain: "After a direct text edit, beak sync (or beak fmt) could not match a node of the old text to any node of the new one, so its id is retired and never reused. This is expected for deleted nodes; for an edited node the new node got a fresh id. Edit through ids to keep them.",
			Wrong:   "-- deleted the line 'let n=len(xs)' #7 by hand, then beak sync",
			Right:   "W508 src/plan.beak:1:1 #7 id lost in sync: let n (was at 2.1)"},
		Info{Code: "W509", Title: "no id sidecar yet", Checked: "M1b",
			Explain: "beak check found a file in a project that has no id sidecar in .beak/ids/ yet, usually a new file that was never synced. Checking goes on and the exit code is not affected, but beak show --ids and beak edit need the sidecar (they stop with E505). Run 'beak sync' (or 'beak fmt') and commit the sidecar with the file.",
			Wrong:   "beak check src/new_module.beak   (never synced: W509)",
			Right:   "beak sync src/new_module.beak"},
	)
}
