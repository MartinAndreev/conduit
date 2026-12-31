// Records the GIFs of a release note in public/media/<version>/, from a real Conduit.
//
//   pnpm capture:clips v0-11-0          all clips of the version
//   pnpm capture:clips v0-11-0 rename   only the named ones
//
// Conduit runs with its own home and a small demo project in a temporary folder, and keeps secrets only in memory.
// It never reads your ~/.conduit or your keychain. Needs macOS, Google Chrome, ffmpeg, Go and the frontend dependencies.
// The clips of a version are in capture/clips/<version>.mjs.
import { execFileSync, spawn } from "node:child_process";
import { cpSync, existsSync, mkdirSync, mkdtempSync, readFileSync, realpathSync, rmSync, statSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { chromium } from "playwright-core";
import sharp from "sharp";
import { screencast } from "./screencast.mjs";

const here = dirname(fileURLToPath(import.meta.url));
const repo = resolve(here, "../..");
const frontend = join(repo, "internal/presentation/gui/frontend");
const [version, ...only] = process.argv.slice(2);
if (!version) throw new Error("Which version? For example: pnpm capture:clips v0-11-0");
const { clips, project } = await import(pathToFileURL(join(here, "clips", `${version}.mjs`)));
const media = join(here, "../public/media", version);
const work = realpathSync(mkdtempSync(join(tmpdir(), "conduit-clips-")));
const sleep = (ms) => new Promise((ok) => setTimeout(ok, ms));
const go = (args, env = {}) => execFileSync(join(repo, "scripts/go.sh"), args, { cwd: repo, stdio: "inherit", env: { ...process.env, ...env } });

const SCALE = 2;
const VIEW = { width: 860, height: 500 };
const GIF_WIDTH = 1200;
const AT_ONCE = 2;

function build() {
  const keychain = join(work, "keychain.go");
  writeFileSync(keychain, "//go:build darwin\n\npackage credentialsinfra\n\ntype OSKeychainStore = MemoryStore\n\nfunc NewOSKeychainStore() *OSKeychainStore { return NewMemoryStore() }\n");
  const overlay = join(work, "overlay.json");
  writeFileSync(overlay, JSON.stringify({ Replace: { [join(repo, "internal/credentialsinfra/keychain_darwin.go")]: keychain } }));
  go(["build", "-overlay", overlay, "-o", join(work, "bin/conduit"), "./cmd/conduit"]);
  go(["install", "golang.org/x/tools/gopls@latest"], { GOBIN: join(work, "bin") });
}

async function startDaemon() {
  const home = join(work, "home");
  mkdirSync(home);
  const path = [join(work, "bin"), dirname(process.execPath), dirname(execFileSync("which", ["go"]).toString().trim()), "/usr/bin", "/bin"].join(":");
  const child = spawn(join(work, "bin/conduit"), ["daemon", "--home", home], { env: { HOME: home, PATH: path, TMPDIR: tmpdir(), DEVELOPER_DIR: "/Library/Developer/CommandLineTools" }, stdio: "ignore" });
  const file = join(home, ".conduit/daemon.json");
  for (let i = 0; i < 100 && !existsSync(file); i++) await sleep(100);
  await sleep(500);
  const { http_url, auth_token } = JSON.parse(readFileSync(file, "utf8"));
  const post = async (url, body) => {
    const response = await fetch(http_url + url, { method: "POST", headers: { Authorization: `Bearer ${auth_token}`, "Content-Type": "application/json", "X-Conduit-Actor": "human" }, body: JSON.stringify(body) });
    if (!response.ok) throw new Error(`${url}: ${await response.text()}`);
    return response.json();
  };
  return { http_url, auth_token, post, stop: () => new Promise((ok) => { child.once("exit", ok); child.kill(); }) };
}

/** The frontend, with /api from the daemon, as in the desktop app. */
async function startFrontend({ http_url, auth_token }) {
  const { createServer } = await import(pathToFileURL(createRequire(join(frontend, "package.json")).resolve("vite")));
  const bootstrap = {
    name: "bootstrap",
    configureServer: (server) => void server.middlewares.use("/api/v1/bootstrap", (_, response) => {
      response.setHeader("Content-Type", "application/json");
      response.end(JSON.stringify({ http_url, auth_token, locale: "en", mode: "proxy" }));
    }),
  };
  const server = await createServer({ root: frontend, configFile: join(frontend, "vite.config.ts"), cacheDir: join(work, "vite"), logLevel: "error", plugins: [bootstrap], server: { host: "127.0.0.1", port: 0, proxy: { "/api": { target: http_url } } } });
  await server.listen();
  return { url: `http://127.0.0.1:${server.httpServer.address().port}/`, close: () => server.close() };
}

/** Each clip has its own copy of the project, so that one does not see the changes of another. */
async function addProject(clip) {
  const root = join(work, clip, project.name);
  cpSync(join(here, "clips", project.name), root, { recursive: true });
  const git = (...args) => execFileSync("git", ["-c", "user.name=Conduit", "-c", "user.email=demo@example.com", ...args], { cwd: root });
  git("init", "--quiet", "--initial-branch=main");
  git("add", "-A");
  git("commit", "--quiet", "-m", "Start");
  const { project: { id } } = await daemon.post("/api/v1/projects", { path: root, name: project.name });
  const created = await daemon.post(`/api/v1/projects/${id}/threads`, { title: project.thread, kind: "free" });
  return { root, selection: { kind: "thread", projectId: id, threadId: (created.thread ?? created).id } };
}

async function recordClip(name, clip) {
  const { root, selection } = await addProject(name);
  const context = await browser.newContext({ viewport: VIEW, deviceScaleFactor: SCALE, colorScheme: "dark", serviceWorkers: "block" });
  await context.addInitScript(([key, value, size]) => {
    localStorage.setItem(key, value);
    localStorage.setItem("conduit.editor.fontSize", size);
  }, ["conduit:last-selection:v1", JSON.stringify(selection), "14"]);
  const page = await context.newPage();
  page.on("pageerror", (error) => console.error("page error:", error.message));
  await page.goto(site.url);
  await page.getByText(project.thread).first().waitFor();
  await sleep(1500);
  const stage = { page, sleep, root, view: VIEW };
  await clip.prepare(stage);
  const frames = await screencast(page, { width: VIEW.width * SCALE, height: VIEW.height * SCALE, dir: mkdtempSync(join(work, `${name}-`)) }, () => clip.play(stage));
  await toGif(name, frames);
  await context.close();
}

async function toGif(name, { list, last }) {
  const file = join(media, `${name}.gif`);
  // One palette for the whole clip and no dithering: the interface has few colors, and unchanged areas cost nothing.
  execFileSync("ffmpeg", ["-y", "-loglevel", "error", "-f", "concat", "-safe", "0", "-i", list, "-vf",
    `fps=12,scale=${GIF_WIDTH}:-2:flags=lanczos,split[a][b];[a]palettegen=max_colors=128:stats_mode=full[p];[b][p]paletteuse=dither=none:diff_mode=rectangle`, "-loop", "0", file]);
  await sharp(last).resize(GIF_WIDTH).webp({ quality: 86 }).toFile(join(media, `${name}.webp`));
  console.log("recorded", name, `${Math.round(statSync(file).size / 1024)} KB`);
}

let daemon, site, browser;
try {
  build();
  mkdirSync(media, { recursive: true });
  daemon = await startDaemon();
  site = await startFrontend(daemon);
  // Without the flag the frames of the recording have the size in CSS pixels.
  browser = await chromium.launch({ channel: "chrome", args: [`--force-device-scale-factor=${SCALE}`] });

  const queue = Object.entries(clips).filter(([name]) => !only.length || only.includes(name));
  await Promise.all(Array.from({ length: AT_ONCE }, async () => {
    for (let next; (next = queue.shift()); ) await recordClip(...next);
  }));
} finally {
  await browser?.close();
  await site?.close();
  await daemon?.stop();
  execFileSync("chmod", ["-R", "u+w", work]);
  rmSync(work, { recursive: true, force: true });
}
