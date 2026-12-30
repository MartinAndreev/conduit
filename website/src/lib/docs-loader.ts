import type { Loader } from "astro/loaders";
import { docsGroups, topicPath } from "../data/docs";
import { repositoryUrl } from "../data/site";

const files = import.meta.glob<string>("../../../docs/**/*.md", { query: "?raw", import: "default", eager: true });
const topics = "start|manifest|panels|viewers|process|events|languages|publish|types|icons";

/** Turns names of topics and paths in the repository into links that work on the site. */
function linkText(markdown: string, file: string, base: string): string {
  const [before = "", list = ""] = markdown.split(/(?<=^## Topics$)/mu);
  const linkedList = list.replace(new RegExp(`^\\| \`(${topics})\``, "gmu"), (_, topic: string) => `| [\`${topic}\`](${base}${topicPath(topic)})`);
  return (before + linkedList)
    .replace(new RegExp(`\`conduit plugin docs (${topics})\``, "gu"), (text, topic: string) => `[${text}](${base}${topicPath(topic)})`)
    .replace(/\]\((\.\.?\/[^)]+)\)/gu, (_, path: string) => `](${new URL(path, `${repositoryUrl}/blob/main/docs/${file}`).href})`);
}

/** Reads the pages from the `docs` folder of the repository, where `conduit plugin docs` gets them too. */
export function docsLoader(): Loader {
  return {
    name: "repository-docs",
    async load({ store, config, parseData, renderMarkdown }) {
      store.clear();
      for (const { id, file, description } of docsGroups.flatMap((group) => group.pages)) {
        if (!file) continue;
        const [, title, body] = /^# (.+)\n([\s\S]*)$/u.exec(files[`../../../docs/${file}`]?.replaceAll("\r\n", "\n") ?? "") ?? [];
        if (!title || !body) throw new Error(`docs/${file} is missing or does not start with a title`);
        const data = await parseData({ id, data: { title, description } });
        store.set({ id, data, rendered: await renderMarkdown(linkText(body, file, config.base)) });
      }
    },
  };
}
