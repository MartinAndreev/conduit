package projects

import (
	"net/url"
	"strings"
)

// AutoApproveRuleKind classifies what harness permission scope a rule matches.
type AutoApproveRuleKind string

const (
	AutoApproveCommand    AutoApproveRuleKind = "command"
	AutoApproveNetwork    AutoApproveRuleKind = "network"
	AutoApproveFilesystem AutoApproveRuleKind = "filesystem"
)

// AutoApproveRule grants automatic approval for a narrowly scoped harness
// permission request inside one project (optionally restricted to one bot).
type AutoApproveRule struct {
	ID      string              `json:"id,omitempty"`
	Kind    AutoApproveRuleKind `json:"kind"`
	Pattern string              `json:"pattern"`
	BotID   string              `json:"bot_id,omitempty"`
	Label   string              `json:"label,omitempty"`
}

// AutoApproveMatch reports whether a harness permission request matched a rule.
type AutoApproveMatch struct {
	Matched bool
	Rule    AutoApproveRule
	Reason  string
}

// NormalizeAutoApproveRules validates, trims, and deduplicates auto-approve rules.
func NormalizeAutoApproveRules(rules []AutoApproveRule) []AutoApproveRule {
	if len(rules) == 0 {
		return nil
	}
	out := make([]AutoApproveRule, 0, len(rules))
	seen := make(map[string]struct{}, len(rules))
	for _, r := range rules {
		kind := AutoApproveRuleKind(strings.ToLower(strings.TrimSpace(string(r.Kind))))
		switch kind {
		case AutoApproveCommand, AutoApproveNetwork, AutoApproveFilesystem:
		default:
			continue
		}
		pattern := strings.TrimSpace(r.Pattern)
		if pattern == "" || pattern == "*" || pattern == "**" {
			// Refuse overly broad blanket wildcards.
			continue
		}
		botID := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(r.BotID)), "@")
		label := strings.TrimSpace(r.Label)
		dedupe := string(kind) + "\x00" + botID + "\x00" + strings.ToLower(pattern)
		if _, exists := seen[dedupe]; exists {
			continue
		}
		seen[dedupe] = struct{}{}
		id := strings.TrimSpace(r.ID)
		out = append(out, AutoApproveRule{
			ID:      id,
			Kind:    kind,
			Pattern: pattern,
			BotID:   botID,
			Label:   label,
		})
	}
	return out
}

// MatchAutoApproveRule checks whether (botID, scopeKind, resource) is safely
// auto-approved by any configured rule, enforcing strict shell-chaining and
// hard-denied safety guardrails first.
func MatchAutoApproveRule(rules []AutoApproveRule, botID, scopeKind, resource string) AutoApproveMatch {
	if len(rules) == 0 {
		return AutoApproveMatch{}
	}
	var wantKind AutoApproveRuleKind
	switch strings.ToLower(strings.TrimSpace(scopeKind)) {
	case "process":
		wantKind = AutoApproveCommand
	case "network":
		wantKind = AutoApproveNetwork
	case "filesystem":
		wantKind = AutoApproveFilesystem
	default:
		return AutoApproveMatch{}
	}

	cleaned := stripSandboxSuffix(resource)
	if cleaned == "" {
		return AutoApproveMatch{}
	}
	if touchesProtectedConduitState(cleaned) {
		return AutoApproveMatch{}
	}

	normBot := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(botID)), "@")
	applicable := make([]AutoApproveRule, 0, len(rules))
	for _, r := range rules {
		if r.Kind != wantKind {
			continue
		}
		if r.BotID != "" && !strings.EqualFold(r.BotID, normBot) {
			continue
		}
		if strings.TrimSpace(r.Pattern) == "" || strings.TrimSpace(r.Pattern) == "*" || strings.TrimSpace(r.Pattern) == "**" {
			continue
		}
		applicable = append(applicable, r)
	}
	if len(applicable) == 0 {
		return AutoApproveMatch{}
	}

	switch wantKind {
	case AutoApproveNetwork:
		host := extractNetworkHost(cleaned)
		if host == "" {
			return AutoApproveMatch{}
		}
		for _, r := range applicable {
			if matchNetworkHost(r.Pattern, host) {
				return AutoApproveMatch{Matched: true, Rule: r, Reason: "matched network rule " + r.Pattern}
			}
		}
		return AutoApproveMatch{}

	case AutoApproveFilesystem:
		target := cleaned
		// Claude formats filesystem scope as "Read /path/to/file".
		if fields := strings.SplitN(cleaned, " ", 2); len(fields) == 2 && isFilesystemToolPrefix(fields[0]) {
			target = strings.TrimSpace(fields[1])
		}
		for _, r := range applicable {
			if matchWildcard(r.Pattern, target) || matchWildcard(r.Pattern, cleaned) {
				return AutoApproveMatch{Matched: true, Rule: r, Reason: "matched filesystem rule " + r.Pattern}
			}
		}
		return AutoApproveMatch{}

	case AutoApproveCommand:
		return matchCommandAgainstRules(applicable, cleaned)
	}

	return AutoApproveMatch{}
}

func stripSandboxSuffix(resource string) string {
	s := strings.TrimSpace(resource)
	for _, suffix := range []string{"\n(outside the sandbox)", "(outside the sandbox)"} {
		s = strings.TrimSuffix(s, suffix)
		s = strings.TrimSpace(s)
	}
	return s
}

func touchesProtectedConduitState(s string) bool {
	lower := strings.ToLower(s)
	for _, needle := range []string{
		"~/.conduit",
		"$home/.conduit",
		".conduit/daemon.json",
		".conduit/conduit.db",
		".conduit/bots",
		".conduit/mcp",
		".conduit/credentials",
	} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func isFilesystemToolPrefix(word string) bool {
	switch word {
	case "Read", "Edit", "Write", "Glob", "Grep", "LS", "NotebookEdit":
		return true
	default:
		return false
	}
}

func extractNetworkHost(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil && u.Hostname() != "" {
			return strings.ToLower(u.Hostname())
		}
	}
	// Bare host or host:port or host/path.
	if idx := strings.IndexByte(s, '/'); idx >= 0 {
		s = s[:idx]
	}
	if idx := strings.IndexByte(s, ':'); idx >= 0 {
		s = s[:idx]
	}
	return strings.ToLower(strings.TrimSpace(s))
}

func matchNetworkHost(pattern, host string) bool {
	p := strings.ToLower(strings.TrimSpace(pattern))
	h := strings.ToLower(strings.TrimSpace(host))
	if p == "" || h == "" {
		return false
	}
	if p == h {
		return true
	}
	if strings.HasPrefix(p, "*.") {
		suffix := p[1:] // ".github.com"
		return strings.HasSuffix(h, suffix) && len(h) > len(suffix)
	}
	return false
}

type shellSegment struct {
	text     string
	afterOp  string // "", ";", "&&", "||", "|"
}

func matchCommandAgainstRules(rules []AutoApproveRule, cmd string) AutoApproveMatch {
	// Reject multiline commands, heredocs, command substitutions, or unsafe redirects.
	if strings.ContainsAny(cmd, "\n\r`") || strings.Contains(cmd, "$(") || strings.Contains(cmd, "<<") {
		return AutoApproveMatch{}
	}
	segments, ok := splitShellSegments(cmd)
	if !ok || len(segments) == 0 {
		return AutoApproveMatch{}
	}

	var firstMatched AutoApproveRule
	hasExplicitRuleMatch := false

	for _, seg := range segments {
		cleanSeg, safeRedirect := stripSafeRedirects(seg.text)
		if !safeRedirect || cleanSeg == "" {
			return AutoApproveMatch{}
		}
		if isHardDeniedCommand(cleanSeg) {
			return AutoApproveMatch{}
		}

		// Try matching against configured rules first.
		matched := false
		for _, r := range rules {
			if matchCommandPattern(r.Pattern, cleanSeg) {
				if !hasExplicitRuleMatch {
					firstMatched = r
					hasExplicitRuleMatch = true
				}
				matched = true
				break
			}
		}
		if matched {
			continue
		}

		// Allow pure read-only pipe filters ONLY after a `|` pipe.
		if seg.afterOp == "|" && isSafeReadOnlyPipeFilter(cleanSeg) {
			continue
		}

		// Any unmatched segment blocks auto-approval for the whole command.
		return AutoApproveMatch{}
	}

	if !hasExplicitRuleMatch {
		return AutoApproveMatch{}
	}
	return AutoApproveMatch{
		Matched: true,
		Rule:    firstMatched,
		Reason:  "matched command rule " + firstMatched.Pattern,
	}
}

// splitShellSegments splits a single-line shell command on unquoted `;`, `&&`,
// `||`, and `|`. Returns ok=false on unbalanced quotes or unsupported operators.
func splitShellSegments(cmd string) ([]shellSegment, bool) {
	var out []shellSegment
	var cur strings.Builder
	inSingle := false
	inDouble := false
	escaped := false
	afterOp := ""

	flush := func(nextOp string) {
		text := strings.TrimSpace(cur.String())
		if text != "" {
			out = append(out, shellSegment{text: text, afterOp: afterOp})
		}
		cur.Reset()
		afterOp = nextOp
	}

	for i := 0; i < len(cmd); i++ {
		ch := cmd[i]
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' && !inSingle {
			cur.WriteByte(ch)
			escaped = true
			continue
		}
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			cur.WriteByte(ch)
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			cur.WriteByte(ch)
			continue
		}
		if !inSingle && !inDouble {
			switch ch {
			case ';':
				flush(";")
				continue
			case '&':
				if i+1 < len(cmd) && cmd[i+1] == '&' {
					i++
					flush("&&")
					continue
				}
				// Background `&` is not auto-approved unless part of `2>&1` (handled in redirect check).
				if cur.Len() > 0 && strings.HasSuffix(cur.String(), ">") {
					cur.WriteByte(ch)
					continue
				}
				return nil, false
			case '|':
				if i+1 < len(cmd) && cmd[i+1] == '|' {
					i++
					flush("||")
					continue
				}
				flush("|")
				continue
			}
		}
		cur.WriteByte(ch)
	}
	if inSingle || inDouble || escaped {
		return nil, false
	}
	flush("")
	return out, true
}

// stripSafeRedirects strips benign `2>&1` and `2>/dev/null` redirections and
// rejects any other unquoted `>` or `<` redirection that could write files.
func stripSafeRedirects(seg string) (string, bool) {
	// Check for any unquoted `<` or `>` other than `2>&1` / `2>/dev/null`.
	var b strings.Builder
	inSingle := false
	inDouble := false
	for i := 0; i < len(seg); i++ {
		ch := seg[i]
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			b.WriteByte(ch)
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			b.WriteByte(ch)
			continue
		}
		if !inSingle && !inDouble {
			rest := seg[i:]
			if strings.HasPrefix(rest, "2>&1") {
				i += 3
				continue
			}
			if strings.HasPrefix(rest, "2>/dev/null") {
				i += 10
				continue
			}
			if ch == '>' || ch == '<' {
				return "", false
			}
		}
		b.WriteByte(ch)
	}
	return strings.TrimSpace(b.String()), true
}

// isHardDeniedCommand enforces absolute safety invariants that can NEVER be
// bypassed by any user-configured auto-approve pattern.
func isHardDeniedCommand(seg string) bool {
	tokens := splitSimpleTokens(seg)
	if len(tokens) == 0 {
		return true
	}
	cmd := strings.ToLower(tokens[0])
	switch cmd {
	case "sudo", "su", "doas", "eval", "exec", "rm", "chmod", "chown", "dd", "mkfs", "shutdown", "reboot":
		return true
	}
	// Never auto-approve PR merges (Conduit's hard human-only merge invariant).
	if cmd == "gh" && len(tokens) >= 3 && strings.EqualFold(tokens[1], "pr") && strings.EqualFold(tokens[2], "merge") {
		return true
	}
	// Never auto-approve mutating `gh api` calls.
	if cmd == "gh" && len(tokens) >= 2 && strings.EqualFold(tokens[1], "api") {
		for i := 2; i < len(tokens); i++ {
			t := tokens[i]
			switch t {
			case "-X", "--method":
				if i+1 < len(tokens) && !strings.EqualFold(tokens[i+1], "GET") {
					return true
				}
			case "-f", "-F", "--field", "--raw-field", "--input":
				return true
			}
			if strings.HasPrefix(t, "-X") && len(t) > 2 && !strings.EqualFold(t[2:], "GET") {
				return true
			}
			if strings.HasPrefix(t, "--method=") && !strings.EqualFold(strings.TrimPrefix(t, "--method="), "GET") {
				return true
			}
		}
	}
	// Git guardrails: never auto-approve force push, protected branch pushes, or destructive resets.
	if cmd == "git" && len(tokens) >= 2 {
		// Skip leading git global flags like `-C <dir>`.
		subIdx := 1
		for subIdx < len(tokens) && strings.HasPrefix(tokens[subIdx], "-") {
			if tokens[subIdx] == "-C" || tokens[subIdx] == "-c" {
				subIdx += 2
			} else {
				subIdx++
			}
		}
		if subIdx < len(tokens) {
			sub := strings.ToLower(tokens[subIdx])
			args := tokens[subIdx+1:]
			switch sub {
			case "push":
				for _, a := range args {
					la := strings.ToLower(a)
					if la == "-f" || la == "--force" || strings.HasPrefix(la, "--force-with-lease") || la == "--mirror" || la == "--delete" || la == "-d" || la == "--all" {
						return true
					}
					if isProtectedGitBranchTarget(la) {
						return true
					}
				}
			case "reset":
				for _, a := range args {
					if a == "--hard" {
						return true
					}
				}
			case "clean":
				for _, a := range args {
					if strings.Contains(a, "f") && strings.HasPrefix(a, "-") {
						return true
					}
				}
			}
		}
	}
	return false
}

func isProtectedGitBranchTarget(arg string) bool {
	if strings.HasPrefix(arg, "-") {
		return false
	}
	// Check destination side of refspec `src:dst` or plain branch name.
	target := arg
	if idx := strings.LastIndexByte(target, ':'); idx >= 0 {
		target = target[idx+1:]
	}
	target = strings.TrimPrefix(target, "refs/heads/")
	target = strings.TrimPrefix(target, "origin/")
	switch target {
	case "main", "master", "dev", "develop", "production", "prod", "release":
		return true
	default:
		return false
	}
}

func isSafeReadOnlyPipeFilter(seg string) bool {
	tokens := splitSimpleTokens(seg)
	if len(tokens) == 0 {
		return false
	}
	switch tokens[0] {
	case "jq", "tail", "head", "cut", "grep", "egrep", "fgrep", "rg", "wc", "sort", "uniq", "tr", "cat", "echo":
		return true
	case "sed":
		// Allow read-only sed transformations only (no in-place `-i` edits).
		for _, t := range tokens[1:] {
			if t == "-i" || strings.HasPrefix(t, "-i") || strings.HasPrefix(t, "--in-place") {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func splitSimpleTokens(seg string) []string {
	var tokens []string
	var cur strings.Builder
	inSingle := false
	inDouble := false
	for i := 0; i < len(seg); i++ {
		ch := seg[i]
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			continue
		}
		if !inSingle && !inDouble && (ch == ' ' || ch == '\t') {
			if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteByte(ch)
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

func matchCommandPattern(pattern, cmd string) bool {
	p := strings.TrimSpace(pattern)
	c := strings.TrimSpace(cmd)
	if p == "" || c == "" {
		return false
	}
	if matchWildcard(p, c) {
		return true
	}
	// Ergonomic convenience: `gh pr checks *` also matches bare `gh pr checks`.
	if strings.HasSuffix(p, " *") {
		prefix := strings.TrimSuffix(p, " *")
		if c == prefix {
			return true
		}
	}
	return false
}

// matchWildcard performs glob matching where `*` matches any sequence of bytes.
func matchWildcard(pattern, text string) bool {
	pi, ti := 0, 0
	starIdx, matchIdx := -1, 0
	for ti < len(text) {
		if pi < len(pattern) && pattern[pi] == text[ti] {
			pi++
			ti++
		} else if pi < len(pattern) && pattern[pi] == '*' {
			starIdx = pi
			matchIdx = ti
			pi++
		} else if starIdx != -1 {
			pi = starIdx + 1
			matchIdx++
			ti = matchIdx
		} else {
			return false
		}
	}
	for pi < len(pattern) && pattern[pi] == '*' {
		pi++
	}
	return pi == len(pattern)
}
