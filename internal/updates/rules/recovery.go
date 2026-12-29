package rules

// SwapPhase is how far the exchange of versions is. Each phase is on the disk
// before its first change begins.
type SwapPhase string

const (
	// SwapPrepared means that nothing that is installed has changed.
	SwapPrepared SwapPhase = "prepared"
	// SwapReplacing means that some files can be new. The data is untouched.
	SwapReplacing SwapPhase = "replacing"
	// SwapReplaced means that all files are new, but nobody has seen the new
	// version work. It may have converted the data already.
	SwapReplaced SwapPhase = "replaced"
	// SwapRestoring means that the old files and the old data are going back.
	SwapRestoring SwapPhase = "restoring"
)

type RecoveryKind string

const (
	// RecoveryDiscard deletes the leftovers; the installed files are complete.
	RecoveryDiscard RecoveryKind = "discard"
	// RecoveryFinish puts the remaining new files in place.
	RecoveryFinish RecoveryKind = "finish"
	// RecoveryUndo puts the old files back. The data is still the old one.
	RecoveryUndo RecoveryKind = "undo"
	// RecoveryTry lets the new version start and keeps the way back.
	RecoveryTry RecoveryKind = "try"
	// RecoveryWait changes nothing and leaves the decision to the daemon.
	RecoveryWait RecoveryKind = "wait"
	// RecoveryGoBack puts the old files and the old data back.
	RecoveryGoBack RecoveryKind = "go_back"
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

type RecoveryFacts struct {
	Phase SwapPhase
	Files []FileFacts
	// Started means that the new version came up at least once.
	Started bool
	// Tried means that the new version had its chance to start.
	Tried bool
	// DaemonStarts is true when the program that asks is the daemon that is about
	// to open the data of this update. A window proves nothing about the data.
	DaemonStarts bool
}

// DecideRecovery ends an interrupted update with files and data of one version.
func DecideRecovery(f RecoveryFacts) RecoveryDecision {
	switch f.Phase {
	case SwapPrepared:
		return RecoveryDecision{Kind: RecoveryDiscard, Reason: "the swap did not start"}
	case SwapReplacing:
		return decideReplacing(f.Files)
	case SwapReplaced:
		return decideUnconfirmed(f)
	case SwapRestoring:
		return RecoveryDecision{Kind: RecoveryGoBack, Reason: "going back to the old version was interrupted"}
	}
	return RecoveryDecision{Kind: RecoveryWait, Reason: "another version of Conduit made this update"}
}

// decideReplacing prefers to finish once a file is replaced, because the program
// that repairs may be one of the new files.
func decideReplacing(files []FileFacts) RecoveryDecision {
	missing := 0
	for _, file := range files {
		if file.Installed != FileNew && !file.StagedIntact {
			missing++
		}
	}
	switch {
	case all(files, FileOld):
		return RecoveryDecision{Kind: RecoveryDiscard, Reason: "nothing was replaced"}
	case missing == 0:
		return RecoveryDecision{Kind: RecoveryFinish, Reason: "the new files are here", Updated: true}
	}
	return RecoveryDecision{Kind: RecoveryUndo, Reason: "a new file is missing or damaged"}
}

// decideUnconfirmed is for an update that ended between the exchange and the
// first answer of the new version. The usual cause is a computer that went off,
// which says nothing bad about the new version, and the data may be converted
// already, so the new version gets one start of its own. When that fails too, the
// old version comes back. Once the new version came up it always stays, because
// the data may have work that the kept copy does not have.
func decideUnconfirmed(f RecoveryFacts) RecoveryDecision {
	switch {
	case f.Started:
		return RecoveryDecision{Kind: RecoveryDiscard, Reason: "the new version came up", Updated: true}
	case all(f.Files, FileOld):
		return RecoveryDecision{Kind: RecoveryGoBack, Reason: "the old version is installed again and needs its data"}
	case f.Tried && all(f.Files, FileNew):
		return RecoveryDecision{Kind: RecoveryGoBack, Reason: "the new version did not come up"}
	case f.DaemonStarts:
		// Also for files that a person put there: they are never replaced here.
		return RecoveryDecision{Kind: RecoveryTry, Reason: "the installed version was not started yet", Updated: true}
	}
	return RecoveryDecision{Kind: RecoveryWait, Reason: "the daemon has to start first"}
}

func all(files []FileFacts, state FileState) bool {
	for _, file := range files {
		if file.Installed != state {
			return false
		}
	}
	return true
}

type LeftoversKind string

const (
	LeftoversDelete LeftoversKind = "delete"
	// LeftoversNeeded means that the area has files that a repair needs.
	LeftoversNeeded LeftoversKind = "needed"
)

type LeftoversDecision struct {
	Kind   LeftoversKind
	Reason string
}

// DecideLeftovers protects the only copy of the old version and its data. An
// update without a journal has ended.
func DecideLeftovers(hasJournal bool, phase SwapPhase) LeftoversDecision {
	switch {
	case !hasJournal:
		return LeftoversDecision{Kind: LeftoversDelete, Reason: "the update has ended"}
	case phase == SwapPrepared:
		return LeftoversDecision{Kind: LeftoversDelete, Reason: "nothing has changed yet"}
	}
	return LeftoversDecision{Kind: LeftoversNeeded, Reason: "the update has not ended"}
}
