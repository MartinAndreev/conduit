package rules

import "github.com/MartinAndreev/conduit/internal/semver"

type LocalDaemonKind string

const (
	// LocalDaemonUse means that the running daemon fits this program.
	LocalDaemonUse LocalDaemonKind = "use"
	// LocalDaemonStart means that no daemon runs.
	LocalDaemonStart LocalDaemonKind = "start"
	// LocalDaemonWait means that a daemon has the data but does not answer yet.
	LocalDaemonWait LocalDaemonKind = "wait"
	// LocalDaemonReplace means that a daemon of another version runs, and this program may put its own in place.
	LocalDaemonReplace LocalDaemonKind = "replace"
	// LocalDaemonNewer means that the daemon is of a newer version, which may have changed the data already.
	LocalDaemonNewer LocalDaemonKind = "newer"
)

type LocalDaemonFacts struct {
	Answers       bool
	DataInUse     bool
	DaemonVersion string
	AppVersion    string
	// AppIsDevelopment and DaemonIsDevelopment mark builds from source, which have no order.
	AppIsDevelopment    bool
	DaemonIsDevelopment bool
}

type LocalDaemonDecision struct {
	Kind   LocalDaemonKind
	Reason string
}

// DecideLocalDaemon says what a program that needs the daemon does about it. The
// window and the daemon are made for each other, so only the same version fits.
func DecideLocalDaemon(f LocalDaemonFacts) LocalDaemonDecision {
	switch {
	case !f.Answers && f.DataInUse:
		return LocalDaemonDecision{LocalDaemonWait, "a daemon has the data folder but does not answer"}
	case !f.Answers:
		return LocalDaemonDecision{LocalDaemonStart, "no daemon runs"}
	case f.DaemonVersion == f.AppVersion:
		return LocalDaemonDecision{LocalDaemonUse, "same version"}
	case f.AppIsDevelopment && f.DaemonIsDevelopment:
		return LocalDaemonDecision{LocalDaemonUse, "both are builds from source"}
	case f.AppIsDevelopment || f.DaemonIsDevelopment || !semver.Valid(f.DaemonVersion) || !semver.Valid(f.AppVersion):
		return LocalDaemonDecision{LocalDaemonReplace, "another build runs"}
	case semver.Compare(f.DaemonVersion, f.AppVersion) > 0:
		return LocalDaemonDecision{LocalDaemonNewer, "a newer version runs"}
	default:
		return LocalDaemonDecision{LocalDaemonReplace, "an older version runs"}
	}
}
