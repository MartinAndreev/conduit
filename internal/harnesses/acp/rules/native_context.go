package rules

import "github.com/MartinAndreev/conduit/internal/sessions/provider"

// DecideNativeContextPolicy answers what is proven about one native context
// source for this launch of an ACP agent. Evidence comes from the agent's
// descriptor; the protocol itself proves nothing about what an agent loads.
func DecideNativeContextPolicy(f provider.NativeContextFacts) provider.NativeContextDecision {
	return provider.DecideNativeContext(f)
}

// DecideProtectedPathsPolicy answers whether an ACP agent is proven unable to
// reach Conduit's protected directories for this launch.
func DecideProtectedPathsPolicy(f provider.ProtectedPathsFacts) provider.ProtectedPathsDecision {
	return provider.DecideProtectedPaths(f)
}

// DecideLaunchProtectedPaths answers protected paths for one actual ACP agent
// launch. When a launch planner was configured and could not apply an OS
// sandbox (sandboxPlanned && !sandboxApplied), protected paths stay unknown
// with the sandbox refusal reason regardless of evidence; otherwise the
// descriptor's evidence bound to version, launch hash and platform decides.
func DecideLaunchProtectedPaths(sandboxPlanned, sandboxApplied bool, sandboxRefusal string, f provider.ProtectedPathsFacts) provider.ProtectedPathsDecision {
	if sandboxPlanned && !sandboxApplied {
		reason := sandboxRefusal
		if reason == "" {
			reason = "ACP agent launched without an OS sandbox"
		}
		return provider.ProtectedPathsDecision{Kind: provider.ProtectedPathsUnknown, Reason: reason}
	}
	return DecideProtectedPathsPolicy(f)
}
