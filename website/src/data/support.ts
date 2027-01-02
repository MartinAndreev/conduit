/** What Conduit supports today. Keep in step with internal/harnesses and internal/credentials. */

export interface Harness {
  readonly name: string;
  readonly command: string;
  readonly connection: string;
  readonly readOnly: boolean;
  /** What Conduit switches on at launch, see launch.go and sandbox.go of each harness. */
  readonly limits: string;
}

export const harnesses: readonly Harness[] = [
  { name: "Codex", command: "codex app-server", connection: "App server protocol", readOnly: true, limits: "Writes only to its worktree and temporary folders. No network access." },
  { name: "Claude Code", command: "claude", connection: "Streaming JSON", readOnly: true, limits: "Shell commands run in its sandbox. Web tools are off." },
  { name: "OpenCode", command: "opencode serve", connection: "Local HTTP server", readOnly: true, limits: "On macOS, a system sandbox closes off Conduit's own data. No system sandbox on Windows and Linux." },
  { name: "Antigravity", command: "agy acp", connection: "Agent Client Protocol", readOnly: true, limits: "Shell commands run in its own terminal sandbox. Where your account lacks its auto mode, each command asks first." },
  { name: "fx", command: "fx acp", connection: "Agent Client Protocol", readOnly: false, limits: "No sandbox yet. Use it for work you trust." },
];

export interface Service {
  readonly name: string;
  readonly does: string;
  readonly signIn: string;
}

export interface ServiceGroup {
  readonly title: string;
  readonly services: readonly Service[];
}

export const serviceGroups: readonly ServiceGroup[] = [
  {
    title: "Issue trackers",
    services: [
      { name: "Linear", does: "Issues on the board, comments, status changes", signIn: "Browser or API key" },
      { name: "Jira", does: "Work items on the board, comments, status changes", signIn: "Browser, acli session or API token" },
      { name: "ClickUp", does: "Tasks on the board, comments, status changes", signIn: "Personal token" },
      { name: "GitHub Spec Kit", does: "Specs and task lists read from your repository", signIn: "Not needed" },
      { name: "Conduit cards", does: "Local cards for work that has no ticket", signIn: "Not needed" },
    ],
  },
  {
    title: "Code hosts",
    services: [
      { name: "GitHub", does: "Pull requests, checks and logs, review comments, merge", signIn: "Browser*, gh session or token" },
      { name: "GitLab", does: "Merge requests, pipelines and logs, discussions, merge", signIn: "Browser*, glab session or token" },
    ],
  },
  {
    title: "Remote access",
    services: [
      { name: "Tailscale", does: "Reach your desk from any device on your tailnet", signIn: "Your Tailscale app" },
      { name: "Local Wi-Fi", does: "Pair a phone on the same network", signIn: "QR code" },
      { name: "Cloudflare Tunnel", does: "Quick or named tunnel for access from anywhere", signIn: "cloudflared" },
    ],
  },
];

export const languages = ["Go", "TypeScript and JavaScript", "Python", "Rust", "PHP"] as const;

export const platforms = [
  { name: "macOS", detail: "Apple silicon and Intel", files: ".dmg, .zip, CLI .tar.gz" },
  { name: "Windows", detail: "64-bit x86", files: "setup.exe, .zip" },
  { name: "Linux", detail: "64-bit x86, GTK 3 and WebKitGTK 4.1", files: ".tar.gz with the app and the CLI" },
] as const;
