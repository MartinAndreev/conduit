// Regenerates every screenshot and clip in src/assets/app and public/media, and the README banner in assets/.
//
//   pnpm capture            all shots
//   pnpm capture chat tui   only the named ones
//
// Needs Google Chrome, ffmpeg, python3, Go and the frontend dependencies.
import { spawn, execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright-core";
import sharp from "sharp";
import * as f from "./fixtures.mjs";
import { startMockDaemon } from "./mock-daemon.mjs";

const here = dirname(fileURLToPath(import.meta.url));
const site = resolve(here, "..");
const repo = resolve(site, "..");
const frontend = join(repo, "internal/presentation/gui/frontend");
const shots = join(site, "src/assets/app");
const media = join(site, "public/media");
const work = mkdtempSync(join(tmpdir(), "conduit-capture-"));
const dist = process.env.CONDUIT_DIST ?? join(work, "dist");
const cli = process.env.CONDUIT_BIN ?? join(work, "conduit");
const only = process.argv.slice(2);
const wants = (name) => only.length === 0 || only.includes(name);
const sleep = (ms) => new Promise((ok) => setTimeout(ok, ms));

mkdirSync(shots, { recursive: true });
mkdirSync(media, { recursive: true });
if (!existsSync(dist)) execFileSync("pnpm", ["exec", "vite", "build", "--outDir", dist, "--emptyOutDir"], { cwd: frontend, stdio: "inherit" });
if (!existsSync(cli)) execFileSync(join(repo, "scripts/go.sh"), ["build", "-o", cli, "./cmd/conduit"], { cwd: repo, stdio: "inherit" });

const browser = await chromium.launch({ channel: "chrome", args: ["--disable-features=IsolateSandboxedIframes"] });

async function storefrontFrame() {
  const page = await browser.newPage({ viewport: { width: 1100, height: 700 }, deviceScaleFactor: 2 });
  await page.goto(`file://${join(here, "storefront.html")}`);
  const jpeg = await page.screenshot({ type: "jpeg", quality: 92 });
  await page.close();
  return jpeg.toString("base64");
}
const browserFrame = await storefrontFrame();

async function open({ width = 1440, height = 900, scale = 2, mobile = false, selection } = {}) {
  const daemon = await startMockDaemon({ dist, browserFrame });
  const context = await browser.newContext({ viewport: { width, height }, deviceScaleFactor: scale, colorScheme: "dark", isMobile: mobile, hasTouch: mobile, serviceWorkers: "block" });
  if (selection) await context.addInitScript((s) => localStorage.setItem("conduit:last-selection:v1", JSON.stringify(s)), selection);
  const page = await context.newPage();
  page.on("pageerror", (e) => console.error("page error:", e.message));
  await page.goto(daemon.base);
  await page.getByText("Apple Pay at checkout").first().waitFor();
  await sleep(1200);
  return {
    page, daemon,
    save: async (name) => {
      await page.mouse.move(width - 4, height - 4);
      await sleep(350);
      await sharp(await page.screenshot()).png({ compressionLevel: 9, palette: true, quality: 92 }).toFile(join(shots, `${name}.png`));
      if (daemon.misses.size) console.warn(name, "unmocked:", [...daemon.misses]);
      console.log("saved", name);
    },
    close: async () => { await context.close(); await daemon.close(); },
  };
}

const rail = (page, name) => page.getByLabel("Activity Rail").getByRole("button", { name, exact: false }).first().click();
const tab = (page, name) => page.getByRole("tab", { name }).or(page.getByRole("button", { name })).first().click();

const scenes = {
  async chat() {
    const s = await open();
    await s.page.getByLabel("Right Inspector").getByRole("button").nth(1).click();
    await s.save("chat");
    await s.close();
  },
  async talk() {
    const s = await open({ width: 1080, height: 740 });
    s.daemon.demo.setApprovals([]);
    s.daemon.demo.setMessages(f.visualChat);
    await s.page.getByRole("button", { name: /inspector/i }).first().click();
    await sleep(2500);
    await s.save("talk");
    await s.close();
  },
  async board() {
    const s = await open({ height: 660 });
    await rail(s.page, /Tasks|Kanban|Board/);
    await sleep(700);
    await s.page.getByLabel("Kanban board view").click().catch(() => {});
    await sleep(500);
    await s.save("board");
    await s.close();
  },
  async diff() {
    const s = await open();
    await s.page.getByLabel("Right Inspector").getByRole("button").nth(1).click();
    await tab(s.page, /Editor & Diff/);
    await sleep(700);
    await s.save("diff");
    await s.close();
  },
  async browser() {
    const s = await open();
    await tab(s.page, /^Browser$/);
    await sleep(1200);
    await s.save("browser");
    await s.close();
  },
  async terminal() {
    const s = await open();
    await tab(s.page, /^Terminal$/);
    await sleep(1200);
    await s.save("terminal");
    await s.close();
  },
  async memory() {
    const s = await open();
    await tab(s.page, /^Memory$/);
    await sleep(700);
    await s.save("memory");
    await s.close();
  },
  async automations() {
    const s = await open({ width: 1040, height: 640 });
    await rail(s.page, /Automations/);
    await sleep(900);
    await s.save("automations");
    await s.close();
  },
  async bot() {
    const s = await open({ selection: { kind: "bot", botId: "assistant" } });
    await s.save("bot");
    await s.close();
  },
  async mobile() {
    const s = await open({ width: 390, height: 844, scale: 3, mobile: true, selection: { kind: "thread", projectId: "p_store", threadId: "t_checkout" } }).catch((e) => { console.error(e.message); return null; });
    if (!s) return;
    await s.save("mobile");
    await s.close();
  },
};

async function record(page, name, width, height, play) {
  const cdp = await page.context().newCDPSession(page);
  const frames = [];
  cdp.on("Page.screencastFrame", ({ data, metadata, sessionId }) => {
    frames.push([metadata.timestamp, data]);
    cdp.send("Page.screencastFrameAck", { sessionId }).catch(() => {});
  });
  await cdp.send("Page.startScreencast", { format: "jpeg", quality: 95, maxWidth: width, maxHeight: height });
  await play();
  await cdp.send("Page.stopScreencast");
  const dir = mkdtempSync(join(work, `${name}-`));
  let list = "";
  frames.forEach(([ts, data], i) => {
    writeFileSync(join(dir, `${i}.jpg`), Buffer.from(data, "base64"));
    list += `file '${i}.jpg'\nduration ${Math.max(0.01, (frames[i + 1]?.[0] ?? ts + 2.4) - ts).toFixed(3)}\n`;
  });
  writeFileSync(join(dir, "list.txt"), `${list}file '${frames.length - 1}.jpg'\n`);
  const input = ["-y", "-loglevel", "error", "-f", "concat", "-safe", "0", "-i", join(dir, "list.txt"), "-an"];
  const vf = `fps=24,scale=${width}:${height}:flags=lanczos,format=yuv420p`;
  execFileSync("ffmpeg", [...input, "-vf", vf, "-c:v", "libx264", "-preset", "slow", "-crf", "25", "-movflags", "+faststart", join(media, `${name}.mp4`)]);
  const last = readFileSync(join(dir, `${frames.length - 1}.jpg`));
  await sharp(last).webp({ quality: 86 }).toFile(join(media, `${name}.webp`));
  console.log("recorded", name, `${frames.length} frames`);
}

scenes.run = async () => {
  const s = await open({ width: 1280, height: 800, scale: 1.5 });
  const { demo } = s.daemon;
  const todos = f.todos.map((t) => ({ ...t, Status: "pending" }));
  const mark = (i, Status) => { todos[i] = { ...todos[i], Status }; demo.setTodos([...todos]); };
  demo.setMessages([]);
  demo.setApprovals([]);
  demo.setTodos([...todos]);
  await s.page.getByLabel("Right Inspector").getByRole("button").nth(2).click();
  await sleep(900);
  await record(s.page, "run", 1920, 1200, async () => {
    const box = s.page.getByPlaceholder(/Message @bot/);
    await box.click();
    await box.pressSequentially("@assistant pick up ACME-214, Apple Pay at checkout", { delay: 34 });
    await sleep(350);
    await s.page.keyboard.press("Escape");
    await s.page.getByRole("button", { name: "Send" }).click();
    await sleep(500);
    demo.work("assistant", "start"); await sleep(900);
    demo.work("assistant", "tool", "conduit_pm_get_story"); await sleep(1100);
    demo.work("assistant", "writing"); await sleep(700);
    demo.say("assistant", "Two slices, no shared files:\n\n1. @backend: `POST /payment-intents` accepts a wallet token\n2. @frontend: express button above the card form\n\n@reviewer reads both diffs.");
    demo.done("assistant"); await sleep(1100);
    demo.work("backend", "start"); demo.work("frontend", "start"); mark(0, "in_progress"); mark(1, "in_progress"); await sleep(900);
    demo.work("backend", "tool", "edit api/payment_intents.ts"); await sleep(600);
    demo.work("frontend", "tool", "edit web/checkout/ExpressPay.tsx"); await sleep(1300);
    demo.work("backend", "tool", "pnpm test api/payments"); await sleep(1300);
    demo.say("backend", "Wallet tokens share the card idempotency key. 14 tests pass.", { collapsible: f.chat[2].collapsible });
    demo.done("backend"); mark(0, "done"); await sleep(1300);
    demo.say("frontend", "Express button is in, with a fallback to the card form.", { collapsible: f.chat[3].collapsible });
    demo.done("frontend"); mark(1, "done"); await sleep(700);
    demo.work("reviewer", "start"); mark(2, "in_progress"); await sleep(800);
    demo.work("reviewer", "tool", "git diff main...feat/apple-pay"); await sleep(1400);
    demo.say("reviewer", "Both diffs match the contract. No open comments.");
    demo.done("reviewer"); mark(2, "done"); await sleep(700);
    demo.work("tester", "start"); mark(3, "in_progress"); await sleep(700);
    demo.work("tester", "tool", "browser: open /checkout"); await sleep(1300);
    demo.say("tester", "Checkout works in the browser. 31 tests pass.");
    demo.done("tester"); mark(3, "done"); await sleep(900);
    demo.setApprovals(f.approvals); await sleep(1900);
    await s.page.getByRole("button", { name: "Approve" }).click(); await sleep(500);
    mark(4, "done");
    demo.say("assistant", "ACME-214 is in review. PR **#482** is ready for you to merge."); await sleep(2600);
  });
  await s.close();
};

scenes.social = async () => {
  const page = await browser.newPage({ viewport: { width: 1200, height: 630 } });
  const data = (path, type) => `data:${type};base64,${readFileSync(join(site, path)).toString("base64")}`;
  await page.setContent(`<style>
    @font-face { font-family: Funnel; font-weight: 300 800; src: url(${data("node_modules/@fontsource-variable/funnel-display/files/funnel-display-latin-wght-normal.woff2", "font/woff2")}); }
    body { margin: 0; height: 630px; overflow: hidden; position: relative; background: #f3f1fa; color: #161226; font: 600 74px/1 Funnel; letter-spacing: -0.035em; }
    p { position: absolute; left: 64px; top: 64px; margin: 0; display: flex; align-items: center; gap: 18px; font-size: 40px; letter-spacing: -0.02em; }
    h1 { position: absolute; left: 64px; bottom: 60px; margin: 0; width: 560px; font: inherit; text-wrap: balance; }
    svg { position: absolute; width: 1180px; left: 400px; top: -275px; }
  </style>
  <svg viewBox="0 0 128 128" fill="none" stroke-width="10" stroke-linecap="round"><path d="M 31 53 A 35 35 0 0 1 92 43" stroke="#9333ea"/><path d="M 97 75 A 35 35 0 0 1 36 85" stroke="#12b8dc"/><circle cx="64" cy="64" r="14" fill="#7c3aed"/></svg>
  <p><img width="64" src="${data("src/assets/logo.svg", "image/svg+xml")}">Conduit</p><h1>Your coding agents, on one team</h1>`);
  await page.evaluate(() => document.fonts.ready);
  await sleep(200);
  await sharp(await page.screenshot()).png({ palette: true, quality: 95 }).toFile(join(site, "public/social.png"));
  await page.close();
  console.log("saved social");
};

scenes.banner = async () => {
  const assets = join(repo, "assets");
  mkdirSync(assets, { recursive: true });
  const data = (path, type) => `data:${type};base64,${readFileSync(join(site, path)).toString("base64")}`;
  for (const [theme, paper, ink] of [["light", "#f3f1fa", "#161226"], ["dark", "#161b2a", "#eceef3"]]) {
    const page = await browser.newPage({ viewport: { width: 1280, height: 360 }, deviceScaleFactor: 2 });
    await page.setContent(`<style>
      @font-face { font-family: Funnel; font-weight: 300 800; src: url(${data("node_modules/@fontsource-variable/funnel-display/files/funnel-display-latin-wght-normal.woff2", "font/woff2")}); }
      body { margin: 0; background: transparent; }
      div { height: 360px; overflow: hidden; position: relative; border-radius: 28px; background: ${paper}; color: ${ink}; font: 600 64px/1.02 Funnel; letter-spacing: -0.035em; }
      p { position: absolute; left: 64px; top: 56px; margin: 0; display: flex; align-items: center; gap: 18px; font-size: 40px; letter-spacing: -0.02em; }
      h1 { position: absolute; left: 64px; bottom: 56px; margin: 0; width: 600px; font: inherit; text-wrap: balance; }
      svg { position: absolute; width: 760px; right: -40px; top: -200px; }
    </style>
    <div><svg viewBox="0 0 128 128" fill="none" stroke-width="10" stroke-linecap="round"><path d="M 31 53 A 35 35 0 0 1 92 43" stroke="#9333ea"/><path d="M 97 75 A 35 35 0 0 1 36 85" stroke="#12b8dc"/><circle cx="64" cy="64" r="14" fill="#7c3aed"/></svg>
    <p><img width="64" src="${data("src/assets/logo.svg", "image/svg+xml")}">Conduit</p><h1>Your coding agents, on one team</h1></div>`);
    await page.evaluate(() => document.fonts.ready);
    await sleep(200);
    await sharp(await page.screenshot({ omitBackground: true })).png({ palette: true, quality: 95 }).toFile(join(assets, `banner-${theme}.png`));
    await page.close();
  }
  console.log("saved banner");
};

scenes.tui = async () => {
  const daemon = await startMockDaemon({ dist });
  daemon.demo.reply = async () => {
    await sleep(1800);
    daemon.demo.say("tester", "31 of 31 pass. Checkout works with the wallet button and with a saved card.");
  };
  const home = mkdtempSync(join(work, "home-"));
  mkdirSync(join(home, ".conduit"), { recursive: true });
  writeFileSync(join(home, ".conduit/daemon.json"), JSON.stringify(daemon.descriptor), { mode: 0o600 });
  const [cols, rows] = [138, 36];
  const events = [];
  const keys = [[2.6, "1"], [3.2, "j"], [4.0, "k"], [4.4, "\r"], [5.2, "3"], [6.0, "t"], [7.6, "s"], [9.4, "a"], [11.2, "i"], ...[..."@tester run checkout again"].map((k, i) => [11.6 + i * 0.05, k]), [13.4, "\r"], [18, ""]];
  const child = spawn("python3", [join(here, "terminal_log.py"), String(cols), String(rows), JSON.stringify(keys), cli, "tui", "--home", home, "--auto-start=false"]);
  let buffer = "";
  child.stdout.on("data", (d) => {
    buffer += d;
    const lines = buffer.split("\n");
    buffer = lines.pop();
    for (const l of lines) events.push(JSON.parse(l));
  });
  child.stderr.on("data", (d) => process.stderr.write(d));
  await new Promise((ok) => child.on("close", ok));
  writeFileSync(join(work, "tui.json"), JSON.stringify(events));

  const page = await browser.newPage({ viewport: { width: 1260, height: 760 }, deviceScaleFactor: 2 });
  await page.setContent('<body style="margin:0;background:#0d1015"><div id="t" style="padding:14px 16px"></div>');
  await page.addStyleTag({ path: join(site, "node_modules/@xterm/xterm/css/xterm.css") });
  await page.addScriptTag({ path: join(site, "node_modules/@xterm/xterm/lib/xterm.js") });
  await page.evaluate(([c, r]) => {
    window.term = new window.Terminal({ cols: c, rows: r, fontSize: 14.5, lineHeight: 1.18, fontFamily: "Menlo, monospace", theme: { background: "#0d1015", foreground: "#d8dee9" }, cursorInactiveStyle: "none" });
    window.term.open(document.getElementById("t"));
    window.feed = (s) => window.term.write(Uint8Array.from(s, (ch) => ch.charCodeAt(0)));
  }, [cols, rows]);
  const size = await page.evaluate(() => { const b = document.querySelector(".xterm-screen").getBoundingClientRect(); return [Math.ceil(b.width + 32), Math.ceil(b.height + 28)]; });
  size[0] += size[0] % 2; size[1] += size[1] % 2;
  await page.setViewportSize({ width: size[0], height: size[1] });
  const begin = events.find(([t]) => t > 2)?.[0] ?? 0;
  for (const [t, data] of events) if (t < begin) await page.evaluate((d) => window.feed(d), data);
  await sleep(300);
  await record(page, "tui", size[0] * 2, size[1] * 2, async () => {
    const t0 = Date.now();
    for (const [t, data] of events) {
      if (t < begin) continue;
      const wait = (t - begin) * 1000 - (Date.now() - t0);
      if (wait > 0) await sleep(wait);
      await page.evaluate((d) => window.feed(d), data);
    }
    await sleep(600);
  });
  await page.close();
  await daemon.close();
};

try {
  const queue = Object.keys(scenes).filter(wants);
  await Promise.all([0, 1, 2].map(async () => { for (let n; (n = queue.shift()); ) await scenes[n](); }));
} finally {
  await browser.close();
  rmSync(work, { recursive: true, force: true });
}
