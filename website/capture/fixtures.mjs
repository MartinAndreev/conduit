// Synthetic demo workspace used for every screenshot and clip on the website.
// Shapes mirror internal/presentation/gui/frontend/src/shared/api/types.ts.
// Nothing here comes from a real project, account or person.

const now = Date.now();
const ago = (minutes) => new Date(now - minutes * 60_000).toISOString();
const ahead = (minutes) => new Date(now + minutes * 60_000).toISOString();
const MB = 1024 * 1024;

const face = (a, b, eye = "round") => {
  const eyes = {
    round: '<circle cx="24" cy="33" r="4"/><circle cx="40" cy="33" r="4"/>',
    bar: '<rect x="18" y="30" width="28" height="6" rx="3"/>',
    wink: '<circle cx="24" cy="33" r="4"/><rect x="35" y="31.5" width="10" height="3.5" rx="1.7"/>',
    square: '<rect x="20" y="29" width="8" height="8" rx="2"/><rect x="36" y="29" width="8" height="8" rx="2"/>',
  }[eye];
  return `data:image/svg+xml;utf8,${encodeURIComponent(
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop stop-color="${a}"/><stop offset="1" stop-color="${b}"/></linearGradient></defs><rect width="64" height="64" fill="url(#g)"/><path d="M32 9v8" stroke="#fff" stroke-width="3" stroke-linecap="round"/><circle cx="32" cy="8" r="3.4" fill="#fff"/><rect x="11" y="17" width="42" height="33" rx="11" fill="#0b0e17"/><g fill="#fff">${eyes}</g><path d="M27 43h10" stroke="#fff" stroke-opacity=".55" stroke-width="2.6" stroke-linecap="round"/></svg>`,
  )}`;
};

const model = (harness, id, variant = "high") => ({ kind: "resolved", harness, model: id, variant });

const bot = (id, name, role, avatar, description, mapping, extra = {}) => ({
  id,
  handle: `@${id}`,
  name,
  avatar: name.slice(0, 2).toUpperCase(),
  avatar_image: avatar,
  description,
  role,
  recommended_tier: "reasoning",
  access_policy: "all_threads",
  skills: [],
  groups: [],
  soul: `# ${name}\n\n${description}.`,
  primary_source: "builtin",
  is_builtin: true,
  has_user_override: false,
  has_repo_override: false,
  enabled: true,
  effective_capabilities: ["workspace:read", "git:diff", "chat:send"],
  workspace_writable: role === "coder",
  schedule: { look_around_enabled: id === "scout", look_around_interval: "4h", memory_upkeep_enabled: true, memory_upkeep_cadence: "daily", stale_after_days: 5 },
  notifications: { mute_all: false, needs_permission: true, task_complete: true, couldnt_finish: true },
  mapping,
  ...extra,
});

export const bots = [
  bot("assistant", "Assistant", "assistant", face("#c084fc", "#7c3aed"), "Splits work, tracks threads and asks for approval", model("claude", "claude-opus-5-6"), {
    skills: ["triage", "handover"],
    soul: "# Assistant\n\nYou coordinate the team. Split work into small slices, give each slice one owner, and never merge without a human.\n\n## How you work\n\n- Start from the linked story, not from the chat scrollback.\n- Ask one question when a requirement is missing.\n- Put risky actions behind an approval card.\n\n## Tone\n\nShort, specific, calm.",
  }),
  bot("architect", "Architect", "architect", face("#818cf8", "#4338ca", "square"), "Turns a story into contracts and a plan", model("claude", "claude-opus-5-6")),
  bot("backend", "Backend", "coder", face("#38bdf8", "#0369a1"), "Services, storage and API contracts", model("codex", "gpt-5.3-codex")),
  bot("frontend", "Frontend", "coder", face("#f472b6", "#be185d", "wink"), "React, accessibility and design tokens", model("claude", "claude-sonnet-5-6")),
  bot("reviewer", "Reviewer", "reviewer", face("#fbbf24", "#b45309", "bar"), "Reads the diff against the contract", model("antigravity", "gemini-3-pro")),
  bot("tester", "Tester", "tester", face("#34d399", "#047857", "square"), "Runs the suite and drives the browser", model("opencode", "qwen3-coder", "medium")),
  bot("scout", "Scout", "coder", face("#22d3ee", "#0e7490", "bar"), "Looks around every 4 hours for stale PRs", model("codex", "gpt-5.3-codex", "medium"), { primary_source: "user", is_builtin: false }),
  bot("release", "Release", "coder", face("#fb7185", "#9f1239"), "Changelogs, tags and rollout notes", model("fx", "fx-default", "medium"), { primary_source: "user", is_builtin: false }),
];

export const groups = [
  { id: "feature-crew", name: "Feature crew", description: "Build and review", members: ["architect", "backend", "frontend", "reviewer"] },
];

export const skills = [
  ["plan", "Plan", "Turn a story into slices with owners", "builtin"],
  ["tdd", "TDD", "Red, green, refactor with small commits", "builtin"],
  ["code-review", "Code review", "Review a diff against its contract", "builtin"],
  ["diagnose-bug", "Diagnose bug", "Reproduce first, then explain, then fix", "builtin"],
  ["pr-prep", "PR prep", "Summary, risks and test evidence", "builtin"],
  ["to-tickets", "To tickets", "Split a spec into tracker issues", "builtin"],
  ["stripe-webhooks", "Stripe webhooks", "Signature checks and idempotent handlers", "repo"],
].map(([id, name, description, source]) => ({ id, name, description, source, slash_command: `/${id}` }));

const project = (id, name) => ({
  project: { id, name, canonical_path: `/Users/dev/code/${name}` },
  directory: { kind: "available", canonical_path: `/Users/dev/code/${name}`, name },
});

export const projects = [
  project("p_store", "acme-store"),
  project("p_pay", "payments-api"),
  project("p_mobile", "mobile-app"),
  project("p_design", "design-system"),
  project("p_infra", "infra-live"),
  project("p_docs", "docs-portal"),
];

const thread = (id, project_id, title, minutes, extra = {}) => ({
  id,
  project_id,
  kind: extra.linked_task_id ? "task" : "free",
  status: "active",
  title,
  slug: title.toLowerCase().replace(/[^a-z0-9]+/g, "-"),
  base_branch: "main",
  version: 1,
  created_at: ago(minutes + 240),
  updated_at: ago(minutes),
  ...extra,
});

export const threads = {
  __global__: [thread("g_standup", "__global__", "Morning triage", 95)],
  p_store: [
    thread("t_checkout", "p_store", "Apple Pay at checkout", 1, { integration_worktree_id: "w_checkout", linked_task_kind: "external_story", linked_task_id: "ACME-214" }),
    thread("t_search", "p_store", "Search relevance", 34, { integration_worktree_id: "w_search", linked_task_kind: "external_story", linked_task_id: "ACME-209" }),
    thread("t_cart", "p_store", "Cart rounding bug", 120, { linked_task_kind: "external_story", linked_task_id: "ACME-221" }),
  ],
  p_pay: [
    thread("t_webhooks", "p_pay", "Idempotent webhooks", 12, { integration_worktree_id: "w_webhooks", linked_task_kind: "external_story", linked_task_id: "PAY-88" }),
    thread("t_ledger", "p_pay", "Ledger export", 260),
  ],
  p_mobile: [
    thread("t_offline", "p_mobile", "Offline order history", 48, { integration_worktree_id: "w_offline" }),
    thread("t_push", "p_mobile", "Push permission flow", 400),
  ],
  p_design: [thread("t_tokens", "p_design", "Color tokens v3", 75, { integration_worktree_id: "w_tokens" })],
  p_infra: [thread("t_cost", "p_infra", "Nightly cost report", 510)],
  p_docs: [thread("t_api", "p_docs", "API reference refresh", 700)],
};

const worktree = (ID, ProjectID, ThreadID, Role, BranchName, dirty, owner, parent = "") => ({
  worktree: {
    ID, ProjectID, ThreadID, ParentWorktreeID: parent, Role,
    CanonicalPath: `/Users/dev/.conduit/worktrees/${BranchName.replace("/", "-")}`,
    BranchName, BaseBranch: parent ? "feat/apple-pay" : "main", HeadCommitSHA: "8c41f0e2", Dirty: dirty,
    Availability: "available", Version: 1, SyncedAt: ago(1),
  },
  ...(owner ? { metadata: { worktree_id: ID, project_id: ProjectID, owner_bot_id: owner, updated_at: ago(2) } } : {}),
});

export const worktrees = {
  p_store: [
    worktree("w_checkout", "p_store", "t_checkout", "integration", "feat/apple-pay", true),
    worktree("w_checkout_api", "p_store", "t_checkout", "child", "feat/apple-pay-api", false, "backend", "w_checkout"),
    worktree("w_checkout_ui", "p_store", "t_checkout", "child", "feat/apple-pay-ui", true, "frontend", "w_checkout"),
    worktree("w_search", "p_store", "t_search", "integration", "feat/search-rank", true),
  ],
  p_pay: [worktree("w_webhooks", "p_pay", "t_webhooks", "integration", "fix/webhook-idempotency", false)],
  p_mobile: [worktree("w_offline", "p_mobile", "t_offline", "integration", "feat/offline-orders", true)],
  p_design: [worktree("w_tokens", "p_design", "t_tokens", "integration", "feat/tokens-v3", false)],
};

const pr = (ID, ProjectID, ThreadID, ExternalID, Title, HeadBranch, CIStatus, State = "open", provider = "github") => ({
  ID, ProjectID, ThreadID, WorktreeID: "", Provider: provider, ExternalID, URL: `https://example.com/${ExternalID}`,
  Title, HeadBranch, BaseBranch: "main", State, CIStatus, HasMergeConflicts: false, UnresolvedReviewCount: 0, SyncedAt: ago(1),
});

export const pullRequests = {
  p_store: [
    pr("pr_482", "p_store", "t_checkout", "482", "feat(checkout): Apple Pay express button", "feat/apple-pay", "passing"),
    pr("pr_479", "p_store", "t_search", "479", "feat(search): rank by intent", "feat/search-rank", "pending", "draft"),
  ],
  p_pay: [pr("pr_131", "p_pay", "t_webhooks", "131", "fix(webhooks): dedupe by event id", "fix/webhook-idempotency", "passing", "open", "gitlab")],
};

const trace = (kind, label, detail, duration_ms, status = "ok") => ({ kind, label, detail, status, duration_ms, collapsed: true });

const CHAT = "c_checkout";
let seq = 0;
const msg = (author_kind, author_id, content, minutes, extra = {}) => ({
  id: `m_${++seq}`, conversation_id: CHAT, sequence: seq, author_kind, author_id, content,
  redaction_policy_version: "1", created_at: ago(minutes), ...extra,
});

export const chat = [
  msg("human", "you", "@assistant pick up **ACME-214**. Apple Pay on the checkout page, and saved cards must keep working.", 26, { mentions: ["assistant"] }),
  msg("bot", "assistant", "Read the story and the checkout contract. Two slices, no shared files:\n\n1. @backend: `POST /payment-intents` accepts a wallet token\n2. @frontend: express button above the card form\n\n@reviewer reads both diffs, @tester runs checkout in the browser.", 24, {
    collapsible: [trace("mcp_tool_call", "conduit_pm_get_story ACME-214", "3 acceptance criteria", 610), trace("reasoning", "Checked file ownership for both slices", "No overlap between api/ and web/", 900)],
  }),
  msg("bot", "backend", "Wallet tokens go through the same idempotency key as cards. 14 tests pass in `feat/apple-pay-api`.", 14, {
    collapsible: [trace("tool_activity", "Edited api/payment_intents.ts", "+64 -9", 4200), trace("tool_activity", "pnpm test api/payments", "14 passed", 8100, "passed")],
  }),
  msg("bot", "frontend", "Express button is in place and falls back to the card form when `ApplePaySession` is missing.", 6, {
    collapsible: [trace("tool_activity", "Edited web/checkout/ExpressPay.tsx", "+88 -4", 5200), trace("tool_activity", "Checked focus order and labels", "0 issues", 2300, "passed")],
  }),
  msg("bot", "reviewer", "Both diffs match the contract. One nit: the retry copy says *card* for wallet payments. @frontend fixed it in `8c41f0e`.", 3),
];

// Two bots settle a question with conduit_ask_bot, then one draws the answer with conduit_render_visual.
const box = (x, y, w, title, note, color) => `<g><rect x="${x}" y="${y}" width="${w}" height="58" rx="10" fill="var(--card)" stroke="${color}" stroke-width="2"/><text x="${x + w / 2}" y="${y + 25}" text-anchor="middle" font-weight="600">${title}</text><text x="${x + w / 2}" y="${y + 43}" text-anchor="middle" class="n">${note}</text></g>`;
const arrow = (d) => `<path d="${d}" fill="none" stroke="var(--diagram-line, #64748b)" stroke-width="2" marker-end="url(#a)"/>`;
export const visual = {
  id: "vis_4f1c9a7be2d05836", revision: "1", project_id: "p_store", thread_id: "t_checkout", bot_id: "architect", title: "Payment flow", kind: "diagram",
  has_local_images: false, size_bytes: 2100, created_at: ago(1),
  html: `<style>text{fill:var(--foreground);font:14px var(--font-sans)}.n{fill:var(--muted-foreground);font-size:12px}</style>
<svg viewBox="0 0 660 214" width="100%" role="img" aria-label="Wallet and card payments share one idempotency key"><defs><marker id="a" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="7" markerHeight="7" orient="auto"><path d="M0 0L8 4L0 8z" fill="var(--diagram-line, #64748b)"/></marker></defs>
${box(4, 18, 160, "Wallet button", "ExpressPay.tsx", "var(--chart-1)")}${box(4, 138, 160, "Card form", "CardForm.tsx", "var(--chart-5)")}${box(250, 78, 180, "Payment intent", "key = checkout id", "var(--chart-2)")}${box(516, 78, 140, "Provider", "charged once", "var(--chart-3)")}
${arrow("M164 47C210 47 204 96 247 98")}${arrow("M164 167C210 167 204 118 247 116")}${arrow("M430 107H513")}</svg>`,
};
export const visualChat = [
  msg("human", "you", "@architect can a wallet payment be charged twice if someone retries?", 4, { mentions: ["architect"] }),
  msg("bot", "architect", "@backend which idempotency key do wallet payments use?", 3, { collapsible: [trace("mcp_tool_call", "conduit_search_memory idempotency", "1 decision", 240), trace("mcp_tool_call", "conduit_ask_bot @backend", "asked", 310)] }),
  msg("bot", "backend", "The checkout id. Cards and wallets share it.", 2),
  msg("bot", "architect", `No. Both paths end in the same payment intent, so a retry returns the first result.\n\n::conduit-visual{id="${visual.id}" title="${visual.title}"}`, 1),
];

export const approvals = [
  {
    id: "a_story", project_id: "p_store", thread_id: "t_checkout", conversation_id: CHAT, bot_id: "assistant",
    tool_name: "conduit_pm_update", canonical_args_json: '{"action":"set_status","issue_id":"ACME-214","provider":"linear","status":"In Review"}',
    binding_hash: "sha256:9a4f8b21c0e3", summary: "Update PM issue (linear) ACME-214 [set_status]",
    agent_rationale: "Reviewed, 31 tests pass. Move it to In Review.", status: "pending", version: 1, redaction_policy_version: "1",
    created_at: ago(1), updated_at: ago(1), expires_at: ahead(60),
  },
];

export const notifications = [
  { id: "n1", project_id: "p_store", thread_id: "t_checkout", kind: "approval_pending", severity: "action_required", title: "Move ACME-214 to In Review?", body: "@assistant is waiting for your approval.", approval_id: "a_story", created_at: ago(1) },
  { id: "n2", project_id: "p_pay", thread_id: "t_webhooks", kind: "task_completed", severity: "info", title: "Webhook dedupe is ready", body: "@backend finished PAY-88. CI is green.", created_at: ago(12) },
  { id: "n3", project_id: "p_mobile", thread_id: "t_offline", kind: "deferred_task_triggered", severity: "info", title: "Watcher fired", body: "Android build finished after 11 minutes.", created_at: ago(48) },
];

const dir = (name, path, children) => ({ name, path, kind: "dir", has_children: true, children });
const file = (name, path, size_bytes = 2400) => ({ name, path, kind: "file", size_bytes });

export const fileTree = {
  root_path: "/Users/dev/code/acme-store", worktree_id: "w_checkout",
  entries: [
    dir("api", "api", [file("payment_intents.ts", "api/payment_intents.ts"), file("wallets.ts", "api/wallets.ts"), file("idempotency.ts", "api/idempotency.ts")]),
    dir("web", "web", [
      dir("checkout", "web/checkout", [file("ExpressPay.tsx", "web/checkout/ExpressPay.tsx"), file("CardForm.tsx", "web/checkout/CardForm.tsx"), file("Summary.tsx", "web/checkout/Summary.tsx")]),
      dir("cart", "web/cart", [file("Cart.tsx", "web/cart/Cart.tsx")]),
    ]),
    dir("specs", "specs", [file("checkout.md", "specs/checkout.md")]),
    file("AGENTS.md", "AGENTS.md"),
    file("package.json", "package.json"),
  ],
};

const expressPay = `import { useState } from "react";
import { createPaymentIntent } from "../api/client";
import { useCart } from "../cart/useCart";

type Props = { onPaid: (orderId: string) => void };

export function ExpressPay({ onPaid }: Props) {
  const cart = useCart();
  const [error, setError] = useState<string | null>(null);

  if (!window.ApplePaySession?.canMakePayments()) {
    return null; // The card form below stays the default.
  }

  async function pay() {
    const session = new ApplePaySession(14, cart.toPaymentRequest());
    session.onpaymentauthorized = async ({ payment }) => {
      const intent = await createPaymentIntent({
        source: { kind: "wallet", token: payment.token },
        idempotencyKey: cart.checkoutId,
      });
      if (intent.status !== "succeeded") {
        session.completePayment(ApplePaySession.STATUS_FAILURE);
        setError("That payment did not go through. Try again.");
        return;
      }
      session.completePayment(ApplePaySession.STATUS_SUCCESS);
      onPaid(intent.orderId);
    };
    session.begin();
  }

  return (
    <section aria-label="Express checkout">
      <button className="apple-pay" onClick={pay} />
      {error && <p role="alert">{error}</p>}
    </section>
  );
}
`;

export const fileContent = (path) => ({
  path, name: path.split("/").pop(), language: "typescript", preview: "text", size_bytes: expressPay.length,
  line_count: expressPay.split("\n").length, mod_time: ago(6), content: expressPay,
});

export const changes = {
  worktree_id: "w_checkout", root_path: "/Users/dev/code/acme-store", branch: "feat/apple-pay", head_commit_sha: "8c41f0e2",
  is_git_repo: true, total_additions: 187, total_deletions: 21,
  changes: [
    { path: "web/checkout/ExpressPay.tsx", status: "M", staged: true, unstaged: false, additions: 24, deletions: 6 },
    { path: "api/payment_intents.ts", status: "M", staged: true, unstaged: false, additions: 64, deletions: 9 },
    { path: "api/wallets.ts", status: "A", staged: true, unstaged: false, additions: 71, deletions: 0 },
    { path: "web/checkout/CardForm.tsx", status: "M", staged: false, unstaged: true, additions: 12, deletions: 6 },
    { path: "specs/checkout.md", status: "M", staged: false, unstaged: true, additions: 16, deletions: 0 },
  ],
};

const diffLines = [
  ["context", 14, 14, "  async function pay() {"],
  ["delete", 15, 0, "    const session = new ApplePaySession(3, request);"],
  ["add", 0, 15, "    const session = new ApplePaySession(14, cart.toPaymentRequest());"],
  ["context", 16, 16, "    session.onpaymentauthorized = async ({ payment }) => {"],
  ["delete", 17, 0, "      const intent = await charge(payment.token);"],
  ["add", 0, 17, "      const intent = await createPaymentIntent({"],
  ["add", 0, 18, '        source: { kind: "wallet", token: payment.token },'],
  ["add", 0, 19, "        idempotencyKey: cart.checkoutId,"],
  ["add", 0, 20, "      });"],
  ["context", 18, 21, '      if (intent.status !== "succeeded") {'],
  ["context", 19, 22, "        session.completePayment(ApplePaySession.STATUS_FAILURE);"],
  ["delete", 20, 0, '        setError("Your card was declined.");'],
  ["add", 0, 23, '        setError("That payment did not go through. Try again.");'],
  ["context", 21, 24, "        return;"],
  ["context", 22, 25, "      }"],
  ["context", 23, 26, "      session.completePayment(ApplePaySession.STATUS_SUCCESS);"],
  ["add", 0, 27, "      onPaid(intent.orderId);"],
  ["context", 24, 28, "    };"],
];

export const fileDiff = (path) => ({
  path, status: "M", language: "typescript", additions: 24, deletions: 6, unified: "",
  hunks: [{
    header: "@@ -14,11 +14,15 @@ export function ExpressPay({ onPaid }: Props) {",
    old_start: 14, old_count: 11, new_start: 14, new_count: 15,
    lines: diffLines.map(([kind, o, n, content]) => ({ kind, ...(o ? { old_line: o } : {}), ...(n ? { new_line: n } : {}), content })),
  }],
});

const todo = (Ordinal, Title, Status, OwnerBotID) => ({
  ID: `td_${Ordinal}`, ProjectID: "p_store", ThreadID: "t_checkout", Ordinal, Title, Details: "", Status, OwnerBotID, BlockerReason: "", Version: 1, CreatedAt: ago(24), UpdatedAt: ago(4),
});

export const todos = [
  todo(0, "Accept wallet tokens in payment intents", "done", "backend"),
  todo(1, "Express button with card fallback", "done", "frontend"),
  todo(2, "Review both diffs", "done", "reviewer"),
  todo(3, "Run checkout in the browser", "in_progress", "tester"),
  todo(4, "Move ACME-214 to In Review", "pending", "assistant"),
];

export const handovers = [{
  ID: "h1", Sequence: 1, AuthorActor: "bot", AuthorID: "backend", BranchName: "feat/apple-pay-api", CommitSHA: "41d0b7aa",
  Summary: "Wallet tokens share the card idempotency key.", CurrentState: "14 tests pass.", NextStep: "Wire the express button.", OpenRisks: "", CreatedAt: ago(14),
}];

const memory = (id, category, content, trust, minutes) => ({ id, version_id: `${id}_v1`, content_hash: "9f82c1e04b", category, status: "active", trust, visibility: "project", content, version: 1, updated_at: ago(minutes), approved: true, sources: [{ kind: "file", path: "specs/checkout.md" }] });

export const memoryRecords = [
  memory("mr1", "decision", "Every payment write carries the checkout id as its idempotency key.", "human_approved", 60),
  memory("mr2", "convention", "Money is stored in minor units. Format only at the edge.", "human_approved", 900),
  memory("mr3", "gotcha", "Safari reports ApplePaySession but returns false in private windows.", "conduit_observed", 1500),
];

export const memoryProposals = [{
  record_id: "mp1", version_id: "mp1_v1", content_hash: "abcdef1234567890", version: 1, category: "gotcha", status: "proposed", trust: "agent_claim", visibility: "attempt",
  content: "Wallet retries reuse the same token for 60 seconds. Ask for a new one after that.", created_at: ago(5), no_source: false, sources: [{ kind: "file", path: "api/wallets.ts" }],
}];

export const notes = [{
  ID: "nt1", ProjectID: "p_store", ThreadID: "t_checkout", Slug: "rollout", Title: "Rollout notes",
  Content: "## Rollout\n\n- [x] Behind the `express-pay` flag\n- [x] 5% of Safari traffic on day one\n- [ ] Compare conversion after a week\n\n> Saved cards stay the default until we have numbers.",
  Pinned: true, Version: 1, UpdatedAt: ago(20),
}];

export const verifications = [
  { ID: "v1", Kind: "test", Status: "passed", Command: "pnpm test", DurationMS: 18400, Summary: "31 passed", FinishedAt: ago(3) },
  { ID: "v2", Kind: "build", Status: "passed", Command: "pnpm build", DurationMS: 9300, Summary: "Built", FinishedAt: ago(2) },
];

const card = (id, project_id, source, key, title, status, priority, assignee, extra = {}) => ({
  id, project_id, project_name: projects.find((p) => p.project.id === project_id).project.name, source, key, title, status,
  status_label: { backlog: "Backlog", in_progress: "In progress", in_review: "In review", done: "Done" }[status],
  priority, position: 100, labels: [], assignee, external_provider: source === "local" ? undefined : source, external_id: key,
  external_url: "https://example.com", created_at: ago(2000), updated_at: ago(30), version: 1, ...extra,
});
const linked = (id, title) => ({ linked_thread: { id, title, slug: id, status: "active" } });
const prChip = (number, ci_status, state = "open") => ({ pr: { number, title: `#${number}`, state, ci_status } });
const progress = (done, total, in_progress = 0) => ({ todo_progress: { total, done, in_progress, blocked: 0 } });

export const cards = [
  card("k1", "p_store", "linear", "ACME-214", "Apple Pay at checkout", "in_review", 1, "assistant", { ...linked("t_checkout", "Apple Pay at checkout"), ...prChip(482, "passing"), ...progress(3, 5, 1), labels: ["Checkout"], handover_count: 1 }),
  card("k2", "p_store", "linear", "ACME-209", "Rank search by intent", "in_progress", 2, "backend", { ...linked("t_search", "Search relevance"), ...prChip(479, "pending", "draft"), ...progress(2, 6, 1), labels: ["Search"] }),
  card("k3", "p_store", "linear", "ACME-221", "Cart total is off by one cent", "in_progress", 1, "tester", { ...linked("t_cart", "Cart rounding bug"), labels: ["Bug"] }),
  card("k4", "p_store", "linear", "ACME-230", "Gift cards at checkout", "backlog", 3, "", { labels: ["Checkout"] }),
  card("k5", "p_pay", "jira", "PAY-88", "Drop duplicate webhook events", "in_review", 1, "backend", { ...linked("t_webhooks", "Idempotent webhooks"), ...prChip(131, "passing"), ...progress(4, 4), labels: ["Reliability"] }),
  card("k6", "p_pay", "jira", "PAY-91", "Refund reasons in the ledger", "backlog", 2, "", { labels: ["Ledger"] }),
  card("k7", "p_mobile", "clickup", "MOB-52", "Order history without a connection", "in_progress", 2, "frontend", { ...linked("t_offline", "Offline order history"), ...progress(5, 9, 2), labels: ["Mobile"] }),
  card("k8", "p_design", "speckit", "SPEC-012", "Color tokens v3", "done", 2, "frontend", { ...progress(8, 8), labels: ["Tokens"] }),
  card("k9", "p_infra", "local", "OPS-7", "Alert when nightly spend jumps 20%", "backlog", 3, "scout", { labels: ["Cost"] }),
  card("k10", "p_docs", "local", "DOC-4", "Generate the API reference in CI", "done", 3, "release", { ...prChip(61, "passing", "merged"), labels: ["Docs"] }),
  card("k11", "p_pay", "jira", "PAY-84", "Rotate signing keys", "done", 1, "release", { ...prChip(127, "passing", "merged") }),
  card("k12", "p_mobile", "clickup", "MOB-57", "Ask for push after the first order", "backlog", 2, "", { labels: ["Mobile"] }),
];

export const board = (projectId) => {
  const list = projectId ? cards.filter((c) => c.project_id === projectId) : cards;
  return {
    scope: projectId ? "project" : "global", project_id: projectId || undefined,
    columns: [["backlog", "Backlog"], ["in_progress", "In progress"], ["in_review", "In review"], ["done", "Done"]].map(([id, title]) => ({ id, title })),
    projects: projects.map((p) => ({ id: p.project.id, name: p.project.name, card_count: cards.filter((c) => c.project_id === p.project.id).length })),
    cards: list,
    providers: [["linear", 4], ["jira", 3], ["clickup", 2], ["speckit", 1]].map(([provider, count]) => ({ plugin_id: `conduit.${provider}`, provider, healthy: true, count })),
  };
};

export const pmProviders = [["linear", "Linear"], ["jira", "Jira"], ["clickup", "ClickUp"], ["speckit", "GitHub Spec Kit"]].map(([provider, name]) => ({
  plugin_id: `conduit.${provider}`, provider, name, enabled: true, healthy: true, supports_comment: provider !== "speckit", supports_tasks: provider === "speckit",
}));

const window = (id, label, used_percent, minutes) => ({ id, label, used_percent, resets_at: ahead(minutes), event_count: 40, input_tokens: 182_000, output_tokens: 41_000 });
const quota = (harness_id, plan_type, a, b, tokens) => ({
  harness_id, installed: true, plan_type, used_percent: b, primary_resets_at: ahead(3000), updated_at: ago(1), event_count: 120,
  input_tokens: tokens, output_tokens: Math.round(tokens / 5), cache_read_tokens: tokens * 6, cache_write_tokens: 12_000, cost_micro_usd: 0, duration_ms: 0, hop_count: 0, error_count: 0, source: "local_cli",
  windows: [window("5h", "5h", a, 170), window("weekly", "Weekly", b, 4100)],
});

export const quotas = {
  window: "month", since: ago(40_000), until: ahead(3000),
  summaries: [quota("claude", "max", 18, 34, 482_000), quota("codex", "pro", 9, 21, 361_000), quota("opencode", undefined, 6, 12, 98_000), quota("antigravity", undefined, 4, 11, 121_000), quota("fx", undefined, 1, 3, 22_000)],
};

const catalogModel = (id, label, context_window_tokens, extra = {}) => ({ id, label, context_window_tokens, effort_levels: ["low", "medium", "high"], default_effort: "medium", ...extra });
const harness = (id, label, models, supports_read_only = true) => ({
  id, label, installed: true, executable_path: `/usr/local/bin/${id}`, supports_read_only,
  permission_modes: [{ id: "read_only", label: "Read only", writable: false }, { id: "workspace_write", label: "Workspace write", writable: true }].slice(supports_read_only ? 0 : 1),
  effort_levels: ["low", "medium", "high"], models,
});

export const harnesses = [
  harness("claude", "Claude Code", [catalogModel("claude-opus-5-6", "Claude Opus 5.6", 400_000), catalogModel("claude-sonnet-5-6", "Claude Sonnet 5.6", 400_000), catalogModel("claude-haiku-5-5", "Claude Haiku 5.5", 200_000)]),
  harness("codex", "Codex", [catalogModel("gpt-5.3-codex", "GPT-5.3 Codex", 400_000)]),
  harness("opencode", "OpenCode", [catalogModel("qwen3-coder", "Qwen3 Coder", 256_000, { provider_id: "openrouter" })]),
  harness("antigravity", "Antigravity", [catalogModel("gemini-3-pro", "Gemini 3 Pro", 1_000_000)]),
  harness("fx", "fx", [catalogModel("fx-default", "fx default", 200_000)], false),
];

const ctx = (id, used, limit, warm = true) => {
  const b = bots.find((x) => x.id === id);
  return { bot_id: id, bot_name: b.name, handle: b.handle, avatar_image: b.avatar_image, model: { harness_id: b.mapping.harness, model_id: b.mapping.model, variant: b.mapping.variant }, used_tokens: used, context_limit_tokens: limit, usage_percent: Math.round((used / limit) * 1000) / 10, source: "provider_report", warm_session_active: warm, auto_compact_threshold: 85 };
};

export const conversationContext = (id) => ({
  conversation_id: id, mode: "group", max_usage_percent: 38, total_messages: 24, uncompacted_messages: 24, compacted_through_seq: 0, auto_compact_enabled: true, auto_compact_threshold: 85,
  bots: [ctx("assistant", 152_000, 400_000), ctx("backend", 96_000, 400_000), ctx("frontend", 118_000, 400_000), ctx("reviewer", 61_000, 1_000_000, false)],
});

// Local clock time, `days` from today, so each schedule shows a run that fits its rule.
const at = (days, hour) => { const d = new Date(); d.setDate(d.getDate() + days); d.setHours(hour, 0, 0, 0); return d.toISOString(); };
const untilMonday = () => ((8 - new Date().getDay()) % 7) || 7;

const spec = (kind, hour, extra = {}) => ({ kind, timezone: "Europe/Sofia", hour, minute: 0, ...extra });
const schedule = (id, name, prompt, target_bot_id, harness_id, project_id, s, execution_mode, next_run_at, last_run_at) => ({
  id, scope: project_id ? "project" : "global", project_id, name, prompt, target_bot_id, harness_id, execution_mode, spec: s, wake_policy: "run_on_wake", wake_grace_seconds: 21600,
  enabled: true, next_run_at, last_run_at, last_run_status: "completed", version: 1, created_at: ago(9000), updated_at: ago(300),
});

export const schedules = {
  global_paused: false,
  schedules: [
    schedule("s1", "Morning triage", "Summarize what changed overnight and what needs me.", "assistant", "claude", undefined, spec("weekly", 9, { weekdays: [1, 2, 3, 4, 5] }), "read_only", at(1, 9), at(0, 9)),
    schedule("s2", "Dependency check", "Update patch versions in a worktree and open a draft PR.", "scout", "codex", "p_store", spec("weekly", 7, { weekdays: [1] }), "action_worktree", at(untilMonday(), 7), at(untilMonday() - 7, 7)),
    schedule("s3", "Nightly checkout run", "Run the checkout suite and report flaky tests.", "tester", "opencode", "p_store", spec("daily", 2), "action_worktree", at(1, 2), at(0, 2)),
    schedule("s4", "Stale PR sweep", "Ping owners of PRs with no activity for 3 days.", "scout", "codex", undefined, spec("interval", 0, { interval_minutes: 240 }), "read_only", ahead(140), ago(100)),
  ],
};

export const scheduleRuns = [
  ["r1", "s1", "Morning triage", "assistant", "2 PRs need review. ACME-221 is the only new bug."],
  ["r2", "s3", "Nightly checkout run", "tester", "214 passed. No flaky tests."],
  ["r3", "s2", "Dependency check", "scout", "6 patch updates. Draft PR #477."],
].map(([id, schedule_id, schedule_name, target_bot_id, summary], i) => ({
  id, schedule_id, schedule_name, scope: "global", target_bot_id, trigger_kind: "scheduled", execution_mode: "read_only", status: "completed", summary,
  input_tokens: 42_000, output_tokens: 3_100, cost_micro_usd: 0, started_at: ago(300 + i * 200), finished_at: ago(296 + i * 200),
}));

const rule = (id, name, trigger_kind, target_bot_id, description, filter = {}) => ({
  id, name, description, trigger_kind, filter, target_bot_id, action_kind: "run_bot_turn", prompt_template: description, execution_mode: "action_worktree", enabled: true, trusted: true, source: "user",
  cooldown_seconds: 300, max_triggers_per_hour: 6, max_chain_depth: 2, last_triggered_at: ago(80), created_at: ago(9000), updated_at: ago(80),
});

export const rules = {
  global_paused: false,
  rules: [
    rule("e1", "Fix red CI", "on_ci_failed", "backend", "Read the failing job, fix it, push."),
    rule("e2", "Answer review comments", "on_pr_comment", "frontend", "Reply or fix, then resolve."),
    rule("e3", "Review when a card moves", "on_board_column_changed", "reviewer", "Review the linked thread.", { target_column: "in_review" }),
  ],
};

const agentNode = (id, sub, cpu, rss) => ({ id: `s:${id}`, kind: "agent", label: `@${id}`, subtitle: sub, status: "running", bot_id: id, can_stop: true, cpu_percent: cpu, rss_bytes: rss * MB });

export const resources = {
  collected_at: new Date(now).toISOString(), system_total_bytes: 48 * 1024 * MB, total_rss_bytes: 742 * MB, total_cpu_percent: 14.2, active_pty_count: 2,
  categories: [
    { id: "conduit", label: "Conduit", rss_bytes: 172 * MB, cpu_percent: 1.4, process_count: 2 },
    { id: "agents", label: "Bots & Agents", rss_bytes: 418 * MB, cpu_percent: 10.1, process_count: 4 },
    { id: "terminals", label: "Terminals", rss_bytes: 38 * MB, cpu_percent: 0.6, process_count: 2 },
    { id: "browser", label: "Browser", rss_bytes: 114 * MB, cpu_percent: 2.1, process_count: 2 },
  ],
  tree: [
    { id: "g", kind: "group", label: "acme-store", subtitle: "3 agents, 1 terminal", cpu_percent: 11, rss_bytes: 430 * MB, children: [agentNode("backend", "codex · gpt-5.3-codex", 5.2, 104), agentNode("frontend", "claude · claude-sonnet-5-6", 3.8, 121), agentNode("tester", "opencode · qwen3-coder", 1.1, 88)] },
  ],
  ptys: [], cleanup: { total_worktrees: 9, stale_worktrees: 2, archived_threads: 2, projects: [] },
};

export const awake = { mode: "agent", keep_screen_on: false, active: true, active_work_count: 3, status_label: "Awake while agents work", backend: "caffeinate", supported: true, updated_at: ago(1) };

export const remoteStatus = {
  config: { enabled: true, transport: "tailscale0", port: 47821, hostname: "conduit", enable_https: true, require_device_token: true },
  active_provider: "tailscale", running: true, is_https: true, listen_addr: "100.64.0.12:47821", access_url: "https://studio.example.ts.net", https_url: "https://studio.example.ts.net",
  tailscale: { available: true, ipv4: "100.64.0.12", dns_name: "studio.example.ts.net" },
  lan: { available: true, ipv4: "192.168.1.20", interface_name: "en0" },
  cloudflare: { available: true, version: "2026.12.0", tunnel_mode: "quick" },
  providers: [
    { id: "tailscale", label: "Tailscale", available: true, summary: "Private tailnet with HTTPS", supports_https: true, requires_internet: true },
    { id: "lan", label: "Local Wi-Fi", available: true, summary: "Same network only", supports_https: false, requires_internet: false },
    { id: "cloudflare", label: "Cloudflare Tunnel", available: true, summary: "Quick or named tunnel", supports_https: true, requires_internet: true },
  ],
  active_sessions: [{ id: "d1", label: "Phone", token_preview: "cnd_••••4f2a", created_at: ago(3000), last_seen_at: ago(2), revoked: false }],
  machines: [{ machine_id: "m1", instance_id: "demo", name: "studio", endpoint: "https://studio.example.ts.net", transport: "tailscale0", online: true, self: true }],
};

export const prMonitor = {
  project_id: "p_store", thread_id: "t_checkout", worktree_id: "w_checkout",
  remote: { plugin_id: "conduit.github", provider_name: "github", host: "github.com", repo: "acme/store" },
  active_branch: "feat/apple-pay", base_branch: "main", auth_required: false, synced_at: ago(1),
  pull_requests: [{
    provider: "github", unresolved_review_count: 0, matches_branch: true,
    pr: { id: "482", number: 482, repo: "acme/store", title: "feat(checkout): Apple Pay express button", state: "open", draft: false, head_branch: "feat/apple-pay", head_sha: "8c41f0e2", base_branch: "main", has_conflicts: false, mergeable: true, ci_state: "passing", url: "https://example.com/482" },
    ci: { repo: "acme/store", ref: "8c41f0e", overall: "passing", checks: [{ name: "Unit tests", status: "completed", conclusion: "success" }, { name: "Checkout e2e", status: "completed", conclusion: "success" }, { name: "Bundle size", status: "completed", conclusion: "success" }] },
    comments: [],
  }],
};

export const slashCommands = [
  { command: "/compact", category: "builtin", description: "Summarize older turns" },
  { command: "/pause", category: "builtin", description: "Pause bots in this thread" },
  ...skills.map((s) => ({ command: s.slash_command, category: "skill", description: s.description })),
];

export const terminals = [
  { id: "pty1", project_id: "p_store", thread_id: "t_checkout", worktree_id: "w_checkout", name: "tests", cwd: "/Users/dev/code/acme-store", shell: "zsh", cols: 120, rows: 30, status: "running", shared_with_bots: true, last_actor: "bot", last_bot_id: "tester", pid: 4100, created_at: ago(20), updated_at: ago(1) },
  { id: "pty2", project_id: "p_store", thread_id: "t_checkout", worktree_id: "w_checkout", name: "dev server", cwd: "/Users/dev/code/acme-store", shell: "zsh", cols: 120, rows: 30, status: "running", shared_with_bots: false, last_actor: "human", pid: 4101, created_at: ago(20), updated_at: ago(1) },
];

const c = (code, s) => `\x1b[${code}m${s}\x1b[0m`;
export const terminalOutput = [
  `${c("38;5;141", "acme-store")} ${c("90", "feat/apple-pay")} ${c("32", "❯")} pnpm test checkout`,
  "",
  ` ${c("42;30", " PASS ")} web/checkout/ExpressPay.test.tsx ${c("90", "(9 tests)")}`,
  ` ${c("42;30", " PASS ")} web/checkout/CardForm.test.tsx ${c("90", "(8 tests)")}`,
  ` ${c("42;30", " PASS ")} api/payment_intents.test.ts ${c("90", "(14 tests)")}`,
  "",
  ` ${c("1", "Tests")}  ${c("32", "31 passed")} (31)`,
  ` ${c("1", "Time")}   4.18s`,
  "",
  `${c("38;5;141", "acme-store")} ${c("90", "feat/apple-pay")} ${c("32", "❯")} `,
].join("\r\n");

export const browserTabs = [{
  id: "tab1", project_id: "p_store", thread_id: "t_checkout", profile_key: "p_store", title: "Checkout", url: "http://localhost:3000/checkout", status: "ready", loading: false,
  can_go_back: true, can_go_forward: false, viewport_width: 1100, viewport_height: 700, shared_with_bots: true, created_at: ago(10), updated_at: ago(1),
}];

export const voiceStatus = {
  experimental: true, recording: false, speaking: false, queue_depth: 0, queue: [], models: [], downloads: [], updated_at: ago(1),
  config: { enabled: true, muted: false, language: "auto", stt_model: "parakeet-tdt-0.6b-v3-int8", tts_model_bg: "vits-coqui-bg-cv", tts_model_en: "kokoro-en-v0_19", audio_target: "auto", speech_rate: 1, allow_all_bots: false, allowed_bots: { assistant: true }, bot_voices: {} },
  sidecar: { binary_found: true, running: true, malgo_supported: true, sherpa_available: true },
};

export const homeChat = (botId) => [
  { id: "hm1", conversation_id: `home_${botId}`, sequence: 1, author_kind: "human", author_id: "you", content: "What needs me this morning?", redaction_policy_version: "1", created_at: ago(9) },
  { id: "hm2", conversation_id: `home_${botId}`, sequence: 2, author_kind: "bot", author_id: botId, content: "Three things, most urgent first:\n\n| Thread | Waiting on | Since |\n| --- | --- | --- |\n| Apple Pay at checkout | Your approval on ACME-214 | 1 min |\n| Idempotent webhooks | Your review, CI is green | 12 min |\n| Cart rounding bug | A decision on rounding mode | 2 h |\n\nI can draft the rounding decision if you want.", redaction_policy_version: "1", created_at: ago(8) },
];

export const ids = { CHAT };
