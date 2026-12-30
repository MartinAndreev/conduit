import assert from "node:assert/strict";
import { existsSync, readFileSync, readdirSync } from "node:fs";
import { dirname, extname, join, resolve } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

const site = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const dist = join(site, "dist");
const base = process.env.BASE_PATH ? `${process.env.BASE_PATH.replace(/\/$/u, "")}/` : "/";
const pages = readdirSync(dist, { recursive: true }).filter((file) => file.endsWith(".html"));
const read = (page) => readFileSync(join(dist, page), "utf8");

test("every main page and release note is built", () => {
  for (const page of ["index.html", "docs/index.html", "roadmap/index.html", "releases/index.html"]) assert.ok(pages.includes(page), page);
  for (const note of readdirSync(join(site, "src/content/releases"))) assert.ok(pages.includes(`releases/${note.replace(".md", "")}/index.html`), note);
});

test("internal links, media and anchors resolve", () => {
  for (const page of pages) {
    const from = new URL(base + page.replace(/index\.html$/u, ""), "https://local");
    const html = read(page);
    const targets = [...html.matchAll(/\s(?:href|src|poster)="([^"]+)"/gu)].map((match) => match[1]);
    for (const set of html.matchAll(/\ssrcset="([^"]+)"/gu)) targets.push(...set[1].split(",").map((part) => part.trim().split(" ")[0]));
    for (const target of targets) {
      const url = new URL(target.replaceAll("&amp;", "&"), from);
      if (url.origin !== "https://local") continue;
      assert.ok(url.pathname.startsWith(base), `${page}: ${target} leaves the base path`);
      const relative = decodeURIComponent(url.pathname.slice(base.length));
      const file = extname(relative) ? relative : join(relative, "index.html");
      assert.ok(existsSync(join(dist, file)), `${page}: ${target} does not exist`);
      if (url.hash) assert.match(read(file), new RegExp(`id="${url.hash.slice(1)}"`, "u"), `${page}: ${target} has no anchor`);
    }
  }
});

test("links keep the space around them", () => {
  for (const page of pages) assert.doesNotMatch(read(page), /[a-z,]<a href|<\/a>[a-z]/u, page);
});

test("each page has one h1, a description and alt text on images", () => {
  for (const page of pages) {
    const html = read(page);
    assert.equal(html.match(/<h1[\s>]/gu)?.length, 1, page);
    assert.match(html, /<meta name="description" content="[^"]{20,}"/u, page);
    for (const [image] of html.matchAll(/<img[^>]*>/gu)) assert.match(image, /\salt(?:=|\s)/u, `${page}: ${image}`);
  }
});

test("the home page lists exactly the harnesses that the app ships", () => {
  const packages = readdirSync(resolve(site, "../internal/harnesses"), { withFileTypes: true }).filter((entry) => entry.isDirectory()).map((entry) => entry.name);
  const shipped = packages.filter((name) => !["acp", "internal", "registry"].includes(name)).sort();
  const table = read("index.html").match(/<table class="harness-table">.*?<\/table>/su)[0];
  const listed = [...table.matchAll(/<th scope="row">([^<]+)</gu)].map((match) => match[1].split(" ")[0].toLowerCase()).sort();
  assert.deepEqual(listed, shipped);
});

test("the roadmap separates finished, current and planned work", () => {
  const html = read("roadmap/index.html");
  const sections = Object.fromEntries(html.split('data-roadmap="').slice(1).map((part) => [part.slice(0, part.indexOf('"')), part]));
  assert.deepEqual(Object.keys(sections), ["in-progress", "planned", "done"]);
  assert.match(sections.planned, /Mobile companion app/u);
  assert.match(sections.done, /Terminal UI/u);
  assert.equal(Number(sections.done.match(/Done \((\d+)\)/u)[1]), sections.done.match(/<li/gu).length);
});

test("the sandbox table covers every harness, and docs repeat it", () => {
  const rows = (page) => [...read(page).matchAll(/What limits it<\/th>.*?<\/table>/gsu)].map(([table]) => table.match(/<th scope="row">/gu).length);
  assert.deepEqual([...rows("index.html"), ...rows("docs/index.html")], [5, 5]);
});

test("every file in docs has a page, and its names of topics are links", () => {
  const docs = resolve(site, "../docs");
  const titles = pages.filter((page) => page.startsWith("docs/")).map((page) => read(page).match(/<h1[^>]*>([^<]+)</u)[1]);
  for (const file of readdirSync(docs, { recursive: true }).filter((name) => name.endsWith(".md"))) {
    assert.ok(titles.includes(readFileSync(join(docs, file), "utf8").match(/^# (.+)/u)[1]), `${file} is not in src/data/docs.ts`);
  }
  for (const page of pages) assert.doesNotMatch(read(page), /(?<!<a href="[^"]*">)<code>conduit plugin docs [a-z]+<\/code>/u, page);
  assert.equal(read("docs/plugins/index.html").match(/<td><a href="[^"]+"><code>/gu).length, 9);
});

test("the page with types has every component and icon", () => {
  const html = read("docs/plugins/types/index.html");
  const source = resolve(site, "../internal/plugins/panelui");
  const { components } = JSON.parse(readFileSync(join(source, "components.json"), "utf8"));
  for (const name of Object.keys(components).filter((item) => item !== "Fragment")) assert.match(html, new RegExp(`<h3 id="${name}"`, "u"));
  for (const icon of JSON.parse(readFileSync(join(source, "icons.json"), "utf8"))) assert.ok(html.includes(`<code>${icon}</code>`), icon);
});
