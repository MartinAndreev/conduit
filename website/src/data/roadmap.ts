/** Mirrors the Linear project "Go Rewrite". Move an item here when its issue changes state. */
export interface RoadmapItem {
  readonly title: string;
  readonly detail: string;
}

export interface ShippedArea {
  readonly title: string;
  readonly items: readonly RoadmapItem[];
}

export const inProgress: readonly RoadmapItem[] = [
  {
    title: "Voice models where you want them",
    detail: "Keep speech models in any folder, such as an external drive, and choose Whisper Medium or Large v3 for dictation.",
  },
];

export const planned: readonly RoadmapItem[] = [
  { title: "Blender files", detail: "A plugin that opens .blend files without an export." },
  { title: "Mobile companion app", detail: "Android and iOS apps focused on approvals, replies and checking on a run." },
  { title: "Grok Build", detail: "Direct support over the Agent Client Protocol." },
  { title: "Cursor", detail: "Direct support over the Agent Client Protocol." },
  { title: "Full-text memory search", detail: "Waiting for search support in the Turso database that Conduit stores its data in." },
];

export const shipped: readonly ShippedArea[] = [
  {
    title: "Foundation",
    items: [
      { title: "Go daemon and API", detail: "One local process owns the data. The desktop app, the TUI and the phone all connect to it." },
      { title: "Desktop app", detail: "Uses the web view that comes with your system." },
      { title: "Terminal UI", detail: "The same threads, chats and approvals over the same daemon." },
      { title: "Local database", detail: "Tasks, handovers, notes, checks and usage are stored on your machine." },
      { title: "Parallel by design", detail: "Bots, terminals and the API use all processor cores." },
      { title: "Sandbox and role limits", detail: "Each harness starts with the limits it supports, and each role gets only its own tools." },
      { title: "Security review", detail: "Remote sessions, terminals and language servers were audited and hardened." },
    ],
  },
  {
    title: "Bots and chat",
    items: [
      { title: "Bot profiles", detail: "A role, a personality file, skills and two layers of memory for each bot." },
      { title: "Group chat and direct messages", detail: "Mentions, attachments, slash commands and limits that stop reply loops." },
      { title: "Personal assistant", detail: "Tracks threads and asks for approval with one-click cards." },
      { title: "Model switcher", detail: "Change harness, model or reasoning effort in the middle of a direct chat." },
      { title: "Watchers and timers", detail: "A bot can wait for a build or a deadline and wake itself up." },
      { title: "Conduit tools over MCP", detail: "Bots on different harnesses ask each other questions, share tasks and hand work over." },
      { title: "Visuals in chat", detail: "Bots answer with charts, diagrams, tables and mockups." },
    ],
  },
  {
    title: "Workbench",
    items: [
      { title: "Threads and worktrees", detail: "One integration branch per thread, a child worktree per bot, and safe merge-back." },
      { title: "Shared terminals", detail: "Tabs per worktree that you and the bots both see." },
      { title: "Editor and language servers", detail: "Editing, diffs and diagnostics without leaving the thread." },
      { title: "Browser", detail: "Bots open, click and read pages. You see the same tab." },
      { title: "Browser annotations", detail: "Point at an element, add a note and send it to a bot." },
      { title: "Notes and project memory", detail: "Facts that bots propose and you confirm." },
      { title: "Link previews", detail: "Hover a file or a URL in chat and open it where you need it." },
    ],
  },
  {
    title: "Plugins",
    items: [
      { title: "Panels and file viewers", detail: "Plugins draw with Conduit's own components, in isolation and without network access." },
      { title: "Languages", detail: "Colors and language servers for the editor." },
      { title: "Tools for agents", detail: "A plugin can bring an MCP server. Tools that change something ask first." },
      { title: "Install from Git", detail: "You see what a plugin wants before it runs, and again when it changes." },
    ],
  },
  {
    title: "Boards and services",
    items: [
      { title: "Task board", detail: "All projects together or one at a time." },
      { title: "Linear, Jira, ClickUp and Spec Kit", detail: "Cards from each tracker on the same board." },
      { title: "GitHub and GitLab", detail: "Pull requests, CI logs, review comments and a merge button for people only." },
      { title: "Browser sign-in", detail: "Sign in once or reuse a gh, glab or acli session." },
      { title: "Keychain", detail: "Secrets stay in the keychain of your operating system." },
    ],
  },
  {
    title: "Automation",
    items: [
      { title: "Scheduled tasks", detail: "Once, by interval, by calendar or by cron, with a rule for a sleeping laptop." },
      { title: "Event triggers", detail: "React to a finished task, failed CI, a review comment or a moved card." },
    ],
  },
  {
    title: "Everyday use",
    items: [
      { title: "Remote access and phone app", detail: "Install the web app on your phone and pair it with a QR code." },
      { title: "Three ways to connect", detail: "Tailscale, local Wi-Fi or Cloudflare Tunnel." },
      { title: "Updates from the app", detail: "Conduit shows a new version, installs it, and goes back if it does not start." },
      { title: "Resource monitor", detail: "CPU and memory for every agent and terminal." },
      { title: "Bulk cleanup", detail: "Remove old worktrees in the background." },
      { title: "Keep awake", detail: "Hold off sleep while an agent is working." },
      { title: "Voice (experimental)", detail: "Dictation and spoken replies that run on your machine." },
    ],
  },
];

export const shippedCount = shipped.reduce((total, area) => total + area.items.length, 0);
