package projects

import "testing"

func TestMatchAutoApproveRuleCommandsAndGuardrails(t *testing.T) {
	rules := NormalizeAutoApproveRules([]AutoApproveRule{
		{Kind: AutoApproveCommand, Pattern: "gh pr checks *"},
		{Kind: AutoApproveCommand, Pattern: "gh pr view *"},
		{Kind: AutoApproveCommand, Pattern: "gh run view *"},
		{Kind: AutoApproveCommand, Pattern: "gh api repos/KrestonBulmar/fakturirane.bg/pulls/*"},
		{Kind: AutoApproveCommand, Pattern: "git push * origin conduit/*", BotID: "coder"},
		{Kind: AutoApproveCommand, Pattern: "git push origin conduit/*", BotID: "coder"},
		{Kind: AutoApproveNetwork, Pattern: "github.com"},
		{Kind: AutoApproveNetwork, Pattern: "*.github.com"},
		{Kind: AutoApproveCommand, Pattern: "*"}, // must be dropped by Normalize
	})

	// 1. Compound safe GitHub read commands with pipes & sandbox suffix match.
	m := MatchAutoApproveRule(
		rules,
		"coder",
		"process",
		`gh pr checks 233; gh pr view 233 --json mergeable,mergeStateStatus`+"\n(outside the sandbox)",
	)
	if !m.Matched {
		t.Fatalf("expected compound gh pr read command to auto-approve")
	}

	// 2. Piped read-only filters (`cut`, `sed`, `tail`) after allowed command match.
	m = MatchAutoApproveRule(
		rules,
		"coder",
		"process",
		`gh run view --job 161885055177 --log-failed | cut -f3- | sed -E 's/^[0-9T:.Z-]+ //' | tail -170 (outside the sandbox)`,
	)
	if !m.Matched {
		t.Fatalf("expected piped gh run view to auto-approve")
	}

	// 3. Feature branch push with 2>&1 | tail allowed for coder, NOT for tester.
	pushCmd := `git push -u origin conduit/deveuro-647 2>&1 | tail -20 (outside the sandbox)`
	if !MatchAutoApproveRule(rules, "coder", "process", pushCmd).Matched {
		t.Fatalf("expected coder feature branch push to auto-approve")
	}
	if MatchAutoApproveRule(rules, "tester", "process", pushCmd).Matched {
		t.Fatalf("expected tester NOT to match coder-scoped push rule")
	}

	// 4. Network host + wildcard subdomain match.
	if !MatchAutoApproveRule(rules, "coder", "network", "github.com").Matched {
		t.Fatalf("expected github.com network match")
	}
	if !MatchAutoApproveRule(rules, "coder", "network", "https://api.github.com/repos/a/b").Matched {
		t.Fatalf("expected api.github.com wildcard match")
	}

	// 5. Security guardrails MUST NEVER auto-approve!
	blocked := []struct {
		name string
		cmd  string
	}{
		{"chained unapproved cmd", "gh pr checks 233 && rm -rf /tmp/x"},
		{"command substitution", "gh pr view $(cat ~/.ssh/id_rsa)"},
		{"file overwrite redirect", "gh pr view 233 > /tmp/out.txt"},
		{"gh pr merge", "gh pr merge 233 --squash"},
		{"mutating gh api", "gh api -X POST repos/KrestonBulmar/fakturirane.bg/pulls/233/comments -f body=hi"},
		{"force push", "git push --force origin conduit/deveuro-647"},
		{"push to main", "git push origin main"},
		{"push to dev", "git push origin HEAD:dev"},
		{"conduit state read", "gh pr view 233; cat ~/.conduit/daemon.json"},
		{"sed in-place in pipe", "gh pr view 233 | sed -i '' 's/a/b/' file.txt"},
		{"heredoc", "git push origin conduit/x <<'EOF'\nhi\nEOF"},
	}
	// Even with an overly permissive `gh pr *` / `git push *` rule, guardrails still block.
	broadRules := NormalizeAutoApproveRules([]AutoApproveRule{
		{Kind: AutoApproveCommand, Pattern: "gh *"},
		{Kind: AutoApproveCommand, Pattern: "git push *"},
	})
	for _, tc := range blocked {
		if MatchAutoApproveRule(broadRules, "coder", "process", tc.cmd).Matched {
			t.Fatalf("SECURITY VIOLATION: %s (%q) must NEVER auto-approve", tc.name, tc.cmd)
		}
	}
}
