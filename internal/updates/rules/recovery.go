package rules

type RecoveryKind string

const (
	// RecoveryDiscard deletes the leftovers; the installed files are complete.
	RecoveryDiscard RecoveryKind = "discard"
	// RecoveryFinish puts the remaining new files in place.
	RecoveryFinish RecoveryKind = "finish"
	// RecoveryUndo puts the old files back.
	RecoveryUndo RecoveryKind = "undo"
)

type RecoveryDecision struct {
	Kind   RecoveryKind
	Reason string
	// Updated is true when the new version is the one that stays.
	Updated bool
}

type FileState string

const (
	FileOld FileState = "old"
	FileNew FileState = "new"
	// FileBroken is an installed file that is missing or neither old nor new.
	FileBroken FileState = "broken"
)

// FileFacts describe one file of an interrupted swap.
type FileFacts struct {
	Installed FileState
	// StagedIntact means that the new file still waits and is not damaged.
	StagedIntact bool
}

// DecideRecovery ends an interrupted swap with files of one version only. Once a
// file is replaced it prefers to finish, because the program that repairs may be
// one of the new files.
func DecideRecovery(files []FileFacts) RecoveryDecision {
	installed, missing := map[FileState]int{}, 0
	for _, file := range files {
		installed[file.Installed]++
		if file.Installed != FileNew && !file.StagedIntact {
			missing++
		}
	}
	switch len(files) {
	case installed[FileOld]:
		return RecoveryDecision{Kind: RecoveryDiscard, Reason: "nothing was replaced"}
	case installed[FileNew]:
		return RecoveryDecision{Kind: RecoveryDiscard, Reason: "everything was replaced", Updated: true}
	}
	if missing == 0 {
		return RecoveryDecision{Kind: RecoveryFinish, Reason: "the other new files are here", Updated: true}
	}
	return RecoveryDecision{Kind: RecoveryUndo, Reason: "a new file is missing or damaged"}
}
