package rules

import (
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
	case current.Level.Rank() > stored.Level.Rank():
		return plugins.ReasonLevelRaised
	case added:
		return plugins.ReasonPermissionsAdded
	case !mayChange && current.ContentHash != stored.ContentHash:
		return plugins.ReasonContentChanged
	}
	return ""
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
	out = append(out, grantChanges(current.Grants, stored.Grants)...)
	if current.ContentHash != stored.ContentHash {
		out = append(out, plugins.ApprovalChange{Kind: plugins.ChangeFiles})
	}
	return out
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
