import source from "../../../docs/plugins/conduit.d.ts?raw";

const text = source.replaceAll("\r\n", "\n");

/** Removes the space that all lines have because they are inside a module. */
const unindent = (code: string) => code.replace(/^ {2}/gmu, "").trim();

function moduleText(name: string): string {
  const start = `declare module '${name}' {\n`;
  const from = text.indexOf(start);
  if (from < 0) throw new Error(`conduit.d.ts has no module ${name}`);
  return text.slice(from + start.length, text.indexOf("\n}", from));
}

const main = moduleText("@conduit/plugin");
const iconType = /^ {2}export type IconName = (.+);\n/mu;
const component = /^ {2}export interface (\w+)Props \{\n[\s\S]*?^ {2}export const \1: .+;\n?/gmu;

export const icons = [...(iconType.exec(main)?.[1] ?? "").matchAll(/"([^"]+)"/gu)].map(([, name]) => name!);
export const components = [...main.matchAll(component)].map(([code, name]) => ({ name: name!, code: unindent(code) }));
/** Hooks, commands and the types that they share. */
export const commands = unindent(main.replace(component, "").replace(iconType, "").replace(/\n{3,}/gu, "\n\n"));
export const pageCommands = unindent(moduleText("@conduit/plugin/html"));
