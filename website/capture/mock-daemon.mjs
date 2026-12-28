// Stand-in for `conduit daemon`: same routes and event stream, demo data only.
// The real React app and the real Bubble Tea TUI both connect to it unchanged.
import { createServer } from "node:http";
import { readFile } from "node:fs/promises";
import { extname, join, normalize } from "node:path";
import { WebSocketServer } from "ws";
import * as f from "./fixtures.mjs";

const types = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png", ".json": "application/json", ".webmanifest": "application/manifest+json", ".woff2": "font/woff2" };
const INSTANCE = "demo";

export async function startMockDaemon({ dist, port = 0, browserFrame = "" }) {
  let cursor = 40;
  let messages = [...f.chat];
  let approvals = [...f.approvals];
  let todos = f.todos.map((t) => ({ ...t }));
  const sockets = new Set();
  const started = new Date().toISOString();

  const emit = (kind, payload = {}) => {
    const env = JSON.stringify({ cursor: ++cursor, instance_id: INSTANCE, event_id: `e${cursor}`, kind, occurred_at: new Date().toISOString(), payload_version: 1, payload });
    for (const s of sockets) s.send(env);
  };
  const conversation = (id, mode, extra = {}) => ({ id, mode, created_at: started, updated_at: started, ...extra });
  const settings = (project_id, thread_id) => ({
    project_id, thread_id, default_addressing: "all", active_bots: ["assistant", "backend", "frontend", "reviewer", "tester"], max_bot_hops: 6, max_concurrent_bots: 4, consecutive_bot_hops: 0, paused: false, version: 1, updated_at: started,
  });

  const demo = {
    emit,
    reply: null, // async () => bot message; answers a sent message the way a harness turn would
    setMessages: (list) => { messages = [...list]; emit("chat.message_created", { conversation_id: f.ids.CHAT }); },
    setApprovals: (list) => { approvals = [...list]; emit("approval.updated"); },
    setTodos: (list) => { todos = list; emit("workbench.todo_updated"); },
    say: (author_id, content, extra = {}) => {
      const sequence = (messages.at(-1)?.sequence ?? 0) + 1;
      const human = author_id === "you";
      messages.push({ id: `live_${sequence}`, conversation_id: f.ids.CHAT, sequence, author_kind: human ? "human" : "bot", author_id, content, redaction_policy_version: "1", created_at: new Date().toISOString(), ...extra });
      emit("chat.message_created", { conversation_id: f.ids.CHAT, author_kind: human ? "human" : "bot", author_id });
    },
    work: (bot_id, phase, detail) => emit(phase === "start" ? "chat.bot_turn_started" : "chat.bot_turn_activity", { conversation_id: f.ids.CHAT, bot_id, mode: "group", project_id: "p_store", thread_id: "t_checkout", base_thread_id: "t_checkout", phase, detail }),
    task: (bot_id, task_id, title, status, detail) => emit("chat.bot_task_updated", { conversation_id: f.ids.CHAT, bot_id, task_id, kind: "subagent", title, status, detail }),
    done: (bot_id) => emit("chat.bot_turn_completed", { conversation_id: f.ids.CHAT, bot_id, mode: "group", project_id: "p_store", thread_id: "t_checkout", base_thread_id: "t_checkout", status: "completed" }),
  };

  const get = (path, q) => {
    const m = (re) => path.match(re);
    let r;
    if (path === "bootstrap") return { http_url: base, auth_token: "demo", instance_id: INSTANCE, locale: "en", mode: "proxy" };
    if (path === "health") return { instance_id: INSTANCE, pid: 4021, state: "running", version: "1.0.0", head_cursor: cursor, active_pty_count: 2, started_at: started, uptime_ms: 5_400_000 };
    if (path === "startup") return { generation: 1, active: false, pending_cleanup: false, snapshot: { operation_id: "s", revision: 5, status: "ready", steps: [], observations: f.harnesses.map((h) => ({ harness: h.id, kind: "found", path: h.executable_path, version: "", capabilities: { session_protocol: "ready", authentication: "ready", models: "ready" } })), diagnostics: [] } };
    if (path === "projects") return { entries: f.projects };
    if (path === "projects/settings") return { projects: {} };
    if (path === "bots") return { bots: f.bots };
    if (path === "groups") return { groups: f.groups };
    if (path === "skills") return { skills: f.skills };
    if (path === "approvals") return { approvals: q.get("status") ? approvals.filter((a) => a.status === q.get("status")) : approvals };
    if (path === "notifications") return { notifications: f.notifications };
    if (path === "telemetry/quota") return f.quotas;
    if (path === "harnesses/catalog") return { harnesses: f.harnesses };
    if (path === "kanban/board") return f.board(q.get("project_id"));
    if (path === "pm/providers") return { providers: f.pmProviders };
    if (path === "schedules") return f.schedules;
    if (path === "schedules/runs") return { runs: f.scheduleRuns };
    if (path === "automations/rules") return f.rules;
    if (path === "automations/executions") return { executions: [] };
    if (path === "remote/status") return f.remoteStatus;
    if (path === "machines") return { machines: f.remoteStatus.machines };
    if (path === "system/resources") return f.resources;
    if (path === "system/awake") return f.awake;
    if (path === "voice/status") return f.voiceStatus;
    if (path === "chat/slash-commands") return { commands: f.slashCommands };
    if (path === `visuals/${f.visual.id}`) return f.visual;
    if (path === "plugins") return { plugins: [] };
    if (path === "credentials") return { backend: "keychain", credentials: [] };
    if (path === "lsp/profiles") return { profiles: [] };
    if (path === "worktrees/cleanup/candidates") return { candidates: [] };
    if (path === "worktrees/cleanup") return { jobs: [] };
    if (path === "bots/home-chats") return { conversations: [] };
    if ((r = m(/^bots\/([^/]+)\/memory$/))) return { bot_id: r[1], scope: "global", content: "## What I learned\n\n- The team prefers one question at a time.\n- Never schedule merges after 17:00 on Friday.", content_hash: "9f82c1", version: 3, updated_at: started };
    if (m(/^bots\/[^/]+\/memory\/history$/)) return { revisions: [] };
    if ((r = m(/^bots\/([^/]+)$/))) return f.bots.find((b) => b.id === r[1]);
    if ((r = m(/^conversations\/home_([^/]+)\/messages$/))) return { messages: Number(q.get("after_seq")) ? [] : f.homeChat(r[1]) };
    if (m(/^conversations\/[^/]+\/messages$/)) {
      const after = Number(q.get("after_seq") ?? 0);
      return { messages: q.get("before_seq") ? [] : messages.filter((x) => x.sequence > after) };
    }
    if ((r = m(/^conversations\/([^/]+)\/context$/))) return f.conversationContext(r[1]);
    if ((r = m(/^conversations\/([^/]+)\/model$/))) {
      const b = f.bots.find((x) => r[1].includes(x.id)) ?? f.bots[0];
      const sel = { harness_id: b.mapping.harness, model_id: b.mapping.model, variant: b.mapping.variant };
      return { conversation_id: r[1], mode: "global_home", direct_chat: true, bot_id: b.id, active: sel, default: sel, overridden: false };
    }
    if ((r = m(/^projects\/([^/]+)\/threads$/))) return { threads: f.threads[r[1]] ?? [] };
    if ((r = m(/^projects\/([^/]+)\/worktrees$/))) return { worktrees: f.worktrees[r[1]] ?? [] };
    if ((r = m(/^projects\/([^/]+)\/threads\/([^/]+)\/worktrees$/))) return { worktrees: (f.worktrees[r[1]] ?? []).filter((w) => w.worktree.ThreadID === r[2]) };
    if ((r = m(/^projects\/([^/]+)\/pull-requests$/))) return { pull_requests: (f.pullRequests[r[1]] ?? []).filter((p) => !q.get("thread_id") || p.ThreadID === q.get("thread_id")) };
    if (m(/\/pr-monitor$/)) return f.prMonitor;
    if ((r = m(/^projects\/([^/]+)\/threads\/([^/]+)\/chat\/settings$/))) return settings(r[1], r[2]);
    if (m(/\/todos$/)) return { todos };
    if (m(/\/handovers$/)) return { handovers: f.handovers };
    if (m(/\/verifications$/)) return { verifications: f.verifications };
    if (m(/\/links$/)) return { links: [] };
    if (m(/\/watchers$/)) return { watchers: [] };
    if (m(/^projects\/[^/]+\/files$/)) return f.fileTree;
    if (m(/^projects\/[^/]+\/file$/)) return f.fileContent(q.get("path"));
    if (m(/^projects\/[^/]+\/changes$/)) return f.changes;
    if (m(/^projects\/[^/]+\/diff$/)) return f.fileDiff(q.get("path"));
    if (m(/^projects\/[^/]+\/memory$/)) return { records: f.memoryRecords };
    if (m(/\/memory\/proposals$/)) return { proposals: f.memoryProposals, has_more: false };
    if (m(/\/memory\/suggestions$/)) return { suggestions: [], has_more: false };
    if (m(/^projects\/[^/]+\/notes$/)) return { notes: f.notes };
    if (m(/^projects\/[^/]+\/terminals$/)) return { terminals: f.terminals };
    if ((r = m(/^terminals\/([^/]+)$/))) return { terminal: f.terminals.find((t) => t.id === r[1]) };
    if (m(/^terminals\/[^/]+\/output$/)) return { output: f.terminalOutput };
    if (m(/^projects\/[^/]+\/browser\/tabs$/)) return { tabs: f.browserTabs };
    if (m(/^browser\/tabs\/[^/]+\/logs$/)) return { tab_id: "tab1", url: "", console: [], network: [], total_redactions: 0 };
    if (m(/^browser\/tabs\/[^/]+$/)) return { tab: f.browserTabs[0] };
    if (m(/^projects\/[^/]+\/settings$/)) return { settings: { project_id: "p_store" } };
    if (m(/\/repo-trust$/)) return { trusted: true };
    return undefined;
  };

  const post = (path, sent, answered = []) => {
    let r;
    if (path === "ws-tickets") return { ticket: "demo", expires_at: new Date(Date.now() + 60_000).toISOString() };
    if ((r = path.match(/^projects\/([^/]+)\/threads\/([^/]+)\/chat$/))) return conversation(r[2] === "t_checkout" ? f.ids.CHAT : `c_${r[2]}`, "group", { project_id: r[1], thread_id: r[2] });
    if ((r = path.match(/^projects\/([^/]+)\/threads\/([^/]+)\/dm\/([^/]+)$/))) return conversation(`dm_${r[3]}`, "thread_dm", { project_id: r[1], thread_id: r[2], dm_bot_id: r[3] });
    if ((r = path.match(/^bots\/([^/]+)\/home-chat$/))) return conversation(`home_${r[1]}`, "global_home", { dm_bot_id: r[1] });
    if ((r = path.match(/^approvals\/([^/]+)\/(approve|dismiss)$/))) {
      const card = approvals.find((a) => a.id === r[1]);
      approvals = approvals.filter((a) => a !== card);
      setTimeout(() => emit("approval.updated"), 30);
      return { card: { ...card, status: r[2] === "approve" ? "executed" : "dismissed" }, approval: card };
    }
    if (path.endsWith("/messages")) return { message: sent, messages: [sent], bot_messages: answered };
    if (path.includes("/browser/tabs/")) return { tab: f.browserTabs[0], ok: true };
    if (path.startsWith("projects/open")) return { kind: "opened", project: f.projects[0].project, directory: f.projects[0].directory };
    return {};
  };

  const misses = new Set();
  const server = createServer(async (req, res) => {
    const url = new URL(req.url, "http://x");
    if (url.pathname.startsWith("/api/v1/")) {
      const path = decodeURIComponent(url.pathname.slice(8));
      let body = "";
      for await (const chunk of req) body += chunk;
      let sent, answered;
      if (path.endsWith("/messages") && req.method === "POST") {
        demo.say("you", JSON.parse(body).content);
        sent = messages.at(-1);
        if (demo.reply) { await demo.reply(); answered = [messages.at(-1)]; }
      }
      const out = req.method === "GET" ? get(path, url.searchParams) : post(path, sent, answered);
      if (out === undefined) misses.add(`${req.method} ${path}`);
      res.writeHead(out === undefined ? 404 : 200, { "content-type": "application/json" });
      return res.end(JSON.stringify(out ?? { error: { code: "not_found", message: path } }));
    }
    const rel = normalize(url.pathname === "/" ? "/index.html" : url.pathname);
    try {
      const data = await readFile(join(dist, rel));
      res.writeHead(200, { "content-type": types[extname(rel)] ?? "application/octet-stream" });
      res.end(data);
    } catch {
      res.writeHead(404).end();
    }
  });

  const wss = new WebSocketServer({ server });
  wss.on("connection", (ws, req) => {
    const path = new URL(req.url, "http://x").pathname;
    if (path === "/api/v1/events") {
      sockets.add(ws);
      ws.on("close", () => sockets.delete(ws));
      const hello = { cursor: 0, instance_id: INSTANCE, event_id: "hello", kind: "stream.hello", occurred_at: started, payload_version: 1, payload: { instance_id: INSTANCE, head_cursor: cursor, oldest_cursor: 1 } };
      ws.send(JSON.stringify(hello));
      ws.send(JSON.stringify({ ...hello, event_id: "end", kind: "stream.replay_end" }));
    } else if (path.includes("/terminals/")) {
      ws.send(JSON.stringify({ type: "snapshot", terminal_id: path.split("/")[4], seq: 1, data: f.terminalOutput }));
    } else if (path.includes("/browser/")) {
      const send = () => ws.send(JSON.stringify({ type: "frame", tab_id: "tab1", seq: 1, mime_type: "image/jpeg", data: browserFrame, width: 1100, height: 700 }));
      send();
      ws.on("message", send);
    }
  });

  await new Promise((ok) => server.listen(port, "127.0.0.1", ok));
  const base = `http://127.0.0.1:${server.address().port}`;
  return { base, demo, misses, descriptor: { instance_id: INSTANCE, pid: process.pid, started_at: started, http_url: base, auth_token: "demo" }, close: () => { for (const c of wss.clients) c.terminate(); server.closeAllConnections(); return new Promise((ok) => server.close(ok)); } };
}
