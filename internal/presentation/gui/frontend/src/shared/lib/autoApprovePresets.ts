import type { ApprovalCardDTO, AutoApproveRuleDTO } from '@/shared/api/types';
import { isHarnessPermission } from '@/shared/lib/approvals';

export interface AutoApprovePreset {
  id: string;
  label: string;
  description: string;
  rules: AutoApproveRuleDTO[];
}

export const AUTO_APPROVE_PRESETS: ReadonlyArray<AutoApprovePreset> = [
  {
    id: 'github_readonly',
    label: 'GitHub Read-Only',
    description: 'gh pr/run/api read commands + github.com network',
    rules: [
      { kind: 'command', pattern: 'gh pr checks *', label: 'GitHub PR checks' },
      { kind: 'command', pattern: 'gh pr view *', label: 'GitHub PR view' },
      { kind: 'command', pattern: 'gh pr list *', label: 'GitHub PR list' },
      { kind: 'command', pattern: 'gh run list *', label: 'GitHub Actions list' },
      { kind: 'command', pattern: 'gh run view *', label: 'GitHub Actions logs' },
      { kind: 'command', pattern: 'gh api repos/*', label: 'GitHub API GET' },
      { kind: 'network', pattern: 'github.com', label: 'GitHub web/git' },
      { kind: 'network', pattern: 'api.github.com', label: 'GitHub API' },
    ],
  },
  {
    id: 'git_feature',
    label: 'Git Feature Branch',
    description: 'fetch, pull, status, diff, commit, push conduit/*',
    rules: [
      { kind: 'command', pattern: 'git status *', label: 'Git status' },
      { kind: 'command', pattern: 'git diff *', label: 'Git diff' },
      { kind: 'command', pattern: 'git fetch *', label: 'Git fetch' },
      { kind: 'command', pattern: 'git pull *', label: 'Git pull' },
      { kind: 'command', pattern: 'git commit *', label: 'Git commit' },
      { kind: 'command', pattern: 'git push origin conduit/*', label: 'Push Conduit branch' },
      { kind: 'command', pattern: 'git push -u origin conduit/*', label: 'Push Conduit branch (-u)' },
    ],
  },
  {
    id: 'tests_lint',
    label: 'Tests & Lint',
    description: 'PHPUnit, PHPStan, Composer, pnpm test, go test',
    rules: [
      { kind: 'command', pattern: 'composer test*', label: 'Composer tests' },
      { kind: 'command', pattern: 'vendor/bin/phpunit *', label: 'PHPUnit' },
      { kind: 'command', pattern: 'php * vendor/bin/phpunit *', label: 'PHPUnit (php)' },
      { kind: 'command', pattern: 'vendor/bin/phpstan *', label: 'PHPStan' },
      { kind: 'command', pattern: 'pnpm test*', label: 'pnpm test' },
      { kind: 'command', pattern: 'go test *', label: 'go test' },
    ],
  },
];

export interface SuggestedAutoApproveOption {
  label: string;
  rule: AutoApproveRuleDTO;
}

const HARD_DENIED_PREFIXES = [
  'sudo',
  'su',
  'doas',
  'rm',
  'chmod',
  'chown',
  'gh pr merge',
  'git reset --hard',
];

function stripSandboxMarker(raw: string): string {
  return raw
    .replace(/\s*\(outside the sandbox\)\s*$/i, '')
    .trim();
}

function extractHost(raw: string): string {
  const trimmed = raw.trim();
  if (/^https?:\/\//i.test(trimmed)) {
    try {
      return new URL(trimmed).hostname.toLowerCase();
    } catch {
      return '';
    }
  }
  return trimmed.split(/[/:]/)[0].toLowerCase();
}

function firstSimpleSegment(cmd: string): string {
  if (/[\n\r`]|<<|\$\(/.test(cmd)) return '';
  const seg = cmd.split(/\s*(?:;|&&|\|\||\|)\s*/)[0]?.trim() ?? '';
  return seg.replace(/\s+2>&1|\s+2>\/dev\/null/g, '').trim();
}

function deriveCommandPatterns(cmd: string): string[] {
  const seg = firstSimpleSegment(cmd);
  if (!seg) return [];
  const lower = seg.toLowerCase();
  if (HARD_DENIED_PREFIXES.some((p) => lower === p || lower.startsWith(`${p} `))) {
    return [];
  }
  const tokens = seg.split(/\s+/).filter(Boolean);
  if (tokens.length === 0) return [];

  const patterns: string[] = [];
  const pushUnique = (p: string) => {
    const clean = p.trim();
    if (clean && clean !== '*' && !patterns.includes(clean)) {
      patterns.push(clean);
    }
  };

  const t0 = tokens[0];
  const t1 = tokens[1] ?? '';
  const t2 = tokens[2] ?? '';

  if (t0 === 'gh' && t1 === 'pr' && t2 && t2 !== 'merge') {
    pushUnique(`gh pr ${t2} *`);
  } else if (t0 === 'gh' && t1 === 'run' && t2) {
    pushUnique(`gh run ${t2} *`);
  } else if (t0 === 'gh' && t1 === 'api' && t2 && !t2.startsWith('-')) {
    const repoMatch = /^(repos\/[^/]+\/[^/]+)/.exec(t2);
    pushUnique(repoMatch ? `gh api ${repoMatch[1]}/*` : 'gh api repos/*');
  } else if (t0 === 'git' && t1 === 'push') {
    if (lower.includes('--force') || lower.includes(' -f')) return [];
    const hasConduitBranch = tokens.some((tok) => tok.includes('conduit/'));
    if (hasConduitBranch) {
      pushUnique(tokens.includes('-u') ? 'git push -u origin conduit/*' : 'git push origin conduit/*');
    } else {
      return [];
    }
  } else if (t0 === 'git' && t1 && ['status', 'diff', 'fetch', 'pull', 'commit', 'log', 'show'].includes(t1)) {
    pushUnique(`git ${t1} *`);
  } else if (t0 === 'php' && tokens.some((tok) => tok.includes('phpunit'))) {
    pushUnique('php * vendor/bin/phpunit *');
  } else if (t0 === 'composer' && t1) {
    pushUnique(`composer ${t1}*`);
  } else if (tokens.length >= 2 && !t1.startsWith('-')) {
    pushUnique(`${t0} ${t1} *`);
  } else if (tokens.length >= 1) {
    pushUnique(`${t0} *`);
  }

  return patterns;
}

/**
 * Generates 1–3 safe, narrowly scoped "Always allow..." options for a pending
 * harness permission approval card.
 */
export function suggestAutoApproveRulesForCard(card: ApprovalCardDTO): SuggestedAutoApproveOption[] {
  if (!isHarnessPermission(card) || !card.canonical_args_json) return [];
  let parsed: { scope_kind?: string; resource?: string } = {};
  try {
    parsed = JSON.parse(card.canonical_args_json) as { scope_kind?: string; resource?: string };
  } catch {
    return [];
  }
  const scopeKind = (parsed.scope_kind ?? '').toLowerCase().trim();
  const resource = stripSandboxMarker(parsed.resource ?? '');
  if (!resource) return [];

  const botId = card.bot_id.replace(/^@/, '').trim();
  const out: SuggestedAutoApproveOption[] = [];

  if (scopeKind === 'network') {
    const host = extractHost(resource);
    if (!host) return [];
    out.push({
      label: `Allow network "${host}" (project)`,
      rule: { kind: 'network', pattern: host },
    });
    if (botId) {
      out.push({
        label: `Allow network "${host}" (@${botId} only)`,
        rule: { kind: 'network', pattern: host, bot_id: botId },
      });
    }
    return out;
  }

  if (scopeKind === 'process') {
    const patterns = deriveCommandPatterns(resource);
    for (const pattern of patterns.slice(0, 2)) {
      out.push({
        label: `Allow "${pattern}" (project)`,
        rule: { kind: 'command', pattern },
      });
    }
    if (patterns[0] && botId) {
      out.push({
        label: `Allow "${patterns[0]}" (@${botId} only)`,
        rule: { kind: 'command', pattern: patterns[0], bot_id: botId },
      });
    }
    return out;
  }

  if (scopeKind === 'filesystem') {
    const stripped = resource.replace(/^(?:Read|Edit|Write|Glob|Grep|LS)\s+/, '').trim();
    const slashIdx = stripped.lastIndexOf('/');
    const dirPattern = slashIdx > 0 ? `${stripped.slice(0, slashIdx)}/*` : stripped;
    if (!dirPattern || dirPattern === '/*') return [];
    out.push({
      label: `Allow path "${dirPattern}" (project)`,
      rule: { kind: 'filesystem', pattern: dirPattern },
    });
    if (botId) {
      out.push({
        label: `Allow path "${dirPattern}" (@${botId} only)`,
        rule: { kind: 'filesystem', pattern: dirPattern, bot_id: botId },
      });
    }
    return out;
  }

  return [];
}

export function isPresetApplied(existing: AutoApproveRuleDTO[], preset: AutoApprovePreset): boolean {
  const keys = new Set(
    existing.map((r) => `${r.kind}\x00${(r.bot_id ?? '').toLowerCase()}\x00${r.pattern.trim().toLowerCase()}`),
  );
  return preset.rules.every((r) =>
    keys.has(`${r.kind}\x00${(r.bot_id ?? '').toLowerCase()}\x00${r.pattern.trim().toLowerCase()}`),
  );
}
