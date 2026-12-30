import { defineConfig } from "astro/config";

const configuredBase = process.env.BASE_PATH ?? "/";
const base = configuredBase.endsWith("/")
  ? configuredBase
  : `${configuredBase}/`;
const site = process.env.SITE_URL;

/** Shows the name in "```json file=plugin.json" above the code. */
const fileNames = {
  name: "file-names",
  pre(node) {
    const file = /(?:^|\s)file=(\S+)/u.exec(this.options.meta?.__raw ?? "")?.[1];
    if (file) node.properties["data-file"] = file;
  },
};

export default defineConfig({
  base,
  markdown: { shikiConfig: { transformers: [fileNames] } },
  ...(site ? { site } : {}),
});
