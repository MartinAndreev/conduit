#!/usr/bin/env node
// Writes the license texts of everything that ships inside the release binaries.
// Usage: node scripts/third-party-notices.mjs [output file]
// Needs Go and the installed frontend packages. A package without a license file is an error.
import { execFileSync } from "node:child_process";
import { existsSync, readFileSync, readdirSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const frontend = join(root, "internal/presentation/gui/frontend");
const output = resolve(process.argv[2] ?? join(root, "THIRD_PARTY_NOTICES.txt"));

// Keep in step with the builds in .github/workflows/release.yml.
const targets = [
  { os: "darwin", arch: "arm64", tags: "desktop,production" },
  { os: "darwin", arch: "amd64", tags: "desktop,production" },
  { os: "windows", arch: "amd64", tags: "desktop,production" },
  { os: "linux", arch: "amd64", tags: "desktop,production,webkit2_41" },
];

const run = (command, args, options) => execFileSync(command, args, { encoding: "utf8", maxBuffer: 64 * 1024 * 1024, ...options });

function goModules() {
  const goroot = run("go", ["env", "GOROOT"], { cwd: root }).trim();
  const modules = new Map([["Go standard library", goroot]]);
  const format = "{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}\t{{.Dir}}{{end}}{{end}}";
  for (const { os, arch, tags } of targets) {
    const env = { ...process.env, GOOS: os, GOARCH: arch, CGO_ENABLED: "1" };
    const listed = run("go", ["list", "-deps", "-tags", tags, "-f", format, "./cmd/conduit", "./cmd/conduit-gui"], { cwd: root, env });
    for (const line of listed.split("\n").filter(Boolean)) modules.set(...line.split("\t"));
  }
  return modules;
}

function npmPackages() {
  // Tailwind is a build tool, but its base styles are copied into the bundle.
  const tailwind = join(frontend, "node_modules/tailwindcss");
  const { version } = JSON.parse(readFileSync(join(tailwind, "package.json"), "utf8"));
  const packages = new Map([[`tailwindcss ${version}`, tailwind]]);
  const licenses = JSON.parse(run("pnpm", ["licenses", "list", "--prod", "--json"], { cwd: frontend }));
  for (const entry of Object.values(licenses).flat()) {
    for (const path of entry.paths) {
      const manifest = JSON.parse(readFileSync(join(path, "package.json"), "utf8"));
      packages.set(`${manifest.name} ${manifest.version}`, path);
    }
  }
  return packages;
}

function licenseText(name, directory) {
  const files = existsSync(directory) ? readdirSync(directory).filter((file) => /^(licen[sc]e|copying|notice|patents)([.-]|$)/iu.test(file)).sort() : [];
  if (!files.some((file) => /^(licen[sc]e|copying)/iu.test(file))) throw new Error(`${name} has no license file in ${directory}`);
  return files.map((file) => readFileSync(join(directory, file), "utf8").replaceAll("\r\n", "\n").trim()).join("\n\n");
}

const namesByText = new Map();
const components = [...goModules(), ...npmPackages()];
for (const [name, directory] of components) {
  const text = licenseText(name, directory);
  namesByText.set(text, [...(namesByText.get(text) ?? []), name]);
}

const rule = "=".repeat(80);
const sections = [...namesByText]
  .map(([text, names]) => ({ text, names: names.sort() }))
  .sort((left, right) => (left.names[0] < right.names[0] ? -1 : 1))
  .map(({ text, names }) => `${rule}\n${names.join("\n")}\n${rule}\n\n${text}\n`);

writeFileSync(output, `Conduit includes the third-party software listed below.\nEach part stays under its own license.\n\n${sections.join("\n")}`);
console.log(`${components.length} components, ${sections.length} license texts -> ${output}`);
