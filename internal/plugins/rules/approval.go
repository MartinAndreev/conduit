package rules

import (
	"maps"
	"slices"

	"github.com/MartinAndreev/conduit/internal/plugins"
)

// ResolveOrigin decides where the folder comes from now. The record of the
// installer counts only while it still describes this folder.
func ResolveOrigin(record *plugins.OriginRecord, dir, contentHash string) plugins.Origin {
	if record != nil {
		switch record.Kind {
		case plugins.OriginGit:
			if record.Repository != "" && contentHash != "" && record.ContentHash == contentHash {
				return record.Origin
			}
		case plugins.OriginDev:
			if record.Path != "" && record.Path == dir {
				return plugins.Origin{Kind: plugins.OriginDev, Path: record.Path}
			}
		}
	}
	return plugins.Origin{Kind: plugins.OriginManual}
}

// DecideApproval answers whether a plugin may run now, from its state on disk
// and the last decision of a human. Anything it does not know asks again.
func DecideApproval(current plugins.ApprovalFacts, stored *plugins.Approval) plugins.ApprovalDecision {
	if current.Builtin {
		return plugins.ApprovalDecision{Kind: plugins.ApprovalNotRequired, Reason: plugins.ReasonBuiltin}
	}
	if current.Level == plugins.LevelData {
		return plugins.ApprovalDecision{Kind: plugins.ApprovalNotRequired, Reason: plugins.ReasonDataOnly}
	}
	if stored == nil || stored.PluginID != current.PluginID {
		return plugins.ApprovalDecision{Kind: plugins.ApprovalRequired, Reason: plugins.ReasonNeverApproved}
	}
	withdrawn := stored.Withdrawn
	if withdrawn != nil && withdrawn.Reason == plugins.ReasonLegacyTrust {
		return plugins.ApprovalDecision{Kind: plugins.ApprovalRequired, Reason: plugins.ReasonLegacyTrust}
	}

	changes := approvalChanges(current, *stored)
	reason := askAgainReason(current, *stored)
	if withdrawn != nil && (reason == "" || withdrawn.Reason == plugins.ReasonRevoked) {
		reason = withdrawn.Reason
	}
	if reason != "" || withdrawn != nil {
		return plugins.ApprovalDecision{Kind: plugins.ApprovalRequired, Reason: reason, Changes: changes}
	}

	granted := plugins.ApprovalDecision{Kind: plugins.ApprovalGranted, Reason: plugins.ReasonUnchanged, Changes: changes}
	if current.ContentHash != stored.ContentHash {
		granted.Reason = plugins.ReasonSameRepository
		if current.Origin.Kind == plugins.OriginDev {
			granted.Reason = plugins.ReasonDevelopmentFolder
		}
	}
	return granted
}

func askAgainReason(current plugins.ApprovalFacts, stored plugins.Approval) plugins.ApprovalReason {
	added := slices.ContainsFunc(grantChanges(current.Grants, stored.Grants), func(c plugins.ApprovalChange) bool { return c.To != "" })
	mayChange := current.Origin.Kind == plugins.OriginGit || current.Origin.Kind == plugins.OriginDev
	switch {
	case current.ContentHash == "" || stored.ContentHash == "" || current.Level.Rank() < 0:
		return plugins.ReasonContentUnknown
	case current.Origin.Kind != stored.Origin.Kind || current.Origin.Path != stored.Origin.Path:
		return plugins.ReasonOriginChanged
	case current.Origin.Repository != stored.Origin.Repository:
		return plugins.ReasonRepositoryChanged
	case IsUnnamedCommit(current.Origin) && current.Origin.Commit != stored.Origin.Commit:
		return plugins.ReasonUnnamedCommit
	case tagMovedFrom(current.Origin, stored) != "":
		return plugins.ReasonTagMoved
	case current.Level.Rank() > stored.Level.Rank():
		return plugins.ReasonLevelRaised
	case added:
		return plugins.ReasonPermissionsAdded
	case len(nowReads(current, stored.Grants)) > 0:
		return plugins.ReasonWriteNowReads
	case !mayChange && current.ContentHash != stored.ContentHash:
		return plugins.ReasonContentChanged
	}
	return ""
}

// IsUnnamedCommit reports a commit that no tag or branch of the repository
// pointed to when it was fetched, so anybody could have written it.
func IsUnnamedCommit(origin plugins.Origin) bool {
	return origin.Kind == plugins.OriginGit && origin.Tag == "" && origin.Branch == ""
}

// tagMovedFrom returns the commit that the tag had before, when it has another
// one now that nobody allowed.
func tagMovedFrom(current plugins.Origin, stored plugins.Approval) string {
	if current.Kind != plugins.OriginGit || current.Tag == "" || current.Repository != stored.Origin.Repository || current.Commit == stored.Origin.Commit {
		return ""
	}
	before := stored.Tags[current.Tag]
	if before == "" && stored.Origin.Tag == current.Tag {
		before = stored.Origin.Commit
	}
	if before == current.Commit {
		return ""
	}
	return before
}

// KnownTags adds the tag of current to the tags that an approval remembers.
func KnownTags(current plugins.Origin, stored *plugins.Approval) map[string]string {
	out := map[string]string{}
	if stored != nil && stored.Origin.Repository == current.Repository {
		maps.Copy(out, stored.Tags)
		if tag := stored.Origin.Tag; tag != "" && out[tag] == "" {
			out[tag] = stored.Origin.Commit
		}
	}
	if current.Kind == plugins.OriginGit && current.Tag != "" {
		out[current.Tag] = current.Commit
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// nowReads finds what the approved version declared as writing and this one
// does not, so that agents would use it without a question.
func nowReads(current plugins.ApprovalFacts, stored plugins.Grants) []plugins.ApprovalChange {
	var out []plugins.ApprovalChange
	for _, granted := range stored.WriteTools {
		if name := writeToolName(granted); slices.Contains(current.Reads.Tools, name) {
			out = append(out, plugins.ApprovalChange{Kind: plugins.ChangeToolNowReads, To: name})
		}
	}
	for _, method := range stored.WriteMethods {
		undeclared := current.Reads.ServerDecides && !slices.Contains(current.Grants.WriteMethods, method)
		if undeclared || slices.Contains(current.Reads.Methods, method) {
			out = append(out, plugins.ApprovalChange{Kind: plugins.ChangeMethodNowReads, To: method})
		}
	}
	return out
}

func approvalChanges(current plugins.ApprovalFacts, stored plugins.Approval) []plugins.ApprovalChange {
	var out []plugins.ApprovalChange
	compare := func(kind plugins.ApprovalChangeKind, from, to string) {
		if from != to {
			out = append(out, plugins.ApprovalChange{Kind: kind, From: from, To: to})
		}
	}
	compare(plugins.ChangeVersion, stored.Version, current.Version)
	compare(plugins.ChangeOrigin, describeOrigin(stored.Origin), describeOrigin(current.Origin))
	compare(plugins.ChangeLevel, string(stored.Level), string(current.Level))
	if before := tagMovedFrom(current.Origin, stored); before != "" {
		out = append(out, plugins.ApprovalChange{Kind: plugins.ChangeTagMoved, From: before, To: current.Origin.Commit})
	}
	loosened := nowReads(current, stored.Grants)
	out = append(out, loosened...)
	for _, change := range grantChanges(current.Grants, stored.Grants) {
		// It is still there, so "removed" would be wrong.
		if !slices.ContainsFunc(loosened, func(l plugins.ApprovalChange) bool { return isSameWriter(l, change) }) {
			out = append(out, change)
		}
	}
	if current.ContentHash != stored.ContentHash {
		out = append(out, plugins.ApprovalChange{Kind: plugins.ChangeFiles})
	}
	return out
}

func isSameWriter(loosened, removed plugins.ApprovalChange) bool {
	switch removed.Kind {
	case plugins.ChangeWriteTool:
		return loosened.Kind == plugins.ChangeToolNowReads && loosened.To == writeToolName(removed.From)
	case plugins.ChangeWriteMethod:
		return loosened.Kind == plugins.ChangeMethodNowReads && loosened.To == removed.From
	}
	return false
}

func grantChanges(current, stored plugins.Grants) []plugins.ApprovalChange {
	var out []plugins.ApprovalChange
	compare := func(kind plugins.ApprovalChangeKind, before, now []string) {
		for _, value := range now {
			if !slices.Contains(before, value) {
				out = append(out, plugins.ApprovalChange{Kind: kind, To: value})
			}
		}
		for _, value := range before {
			if !slices.Contains(now, value) {
				out = append(out, plugins.ApprovalChange{Kind: kind, From: value})
			}
		}
	}
	compare(plugins.ChangePermission, stored.Permissions, current.Permissions)
	compare(plugins.ChangeEvent, stored.Events, current.Events)
	compare(plugins.ChangeProcess, stored.Processes, current.Processes)
	compare(plugins.ChangeCredential, stored.Credentials, current.Credentials)
	compare(plugins.ChangeEnvironment, stored.Environment, current.Environment)
	compare(plugins.ChangeWriteTool, stored.WriteTools, current.WriteTools)
	compare(plugins.ChangeWriteMethod, stored.WriteMethods, current.WriteMethods)
	compare(plugins.ChangeConnectionSecret, stored.ConnectionSecrets, current.ConnectionSecrets)
	compare(plugins.ChangeWriteConnections, writeConnections(stored), writeConnections(current))
	return out
}

func writeConnections(g plugins.Grants) []string {
	if g.WriteConnections {
		return []string{string(plugins.AccessWrite)}
	}
	return nil
}

func describeOrigin(o plugins.Origin) string {
	switch {
	case o.Repository != "":
		return string(o.Kind) + " " + o.Repository
	case o.Path != "":
		return string(o.Kind) + " " + o.Path
	}
	return string(o.Kind)
}
