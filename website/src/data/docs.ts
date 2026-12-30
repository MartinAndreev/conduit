export interface DocsPage {
  /** The address after `docs/`. */
  readonly id: string;
  readonly label: string;
  readonly description: string;
  /** The file in the `docs` folder of the repository. */
  readonly file?: string;
}

export interface DocsGroup {
  readonly label: string;
  readonly pages: readonly DocsPage[];
}

/** The page of a topic of `conduit plugin docs`. */
export const topicPath = (topic: string) => {
  if (topic === "start") return "docs/plugins/";
  return topic === "icons" ? "docs/plugins/types/#icons" : `docs/plugins/${topic}/`;
};

export const docsGroups: readonly DocsGroup[] = [
  { label: "Guide", pages: [{ id: "", label: "Guide", description: "Install Conduit and run your first thread." }] },
  {
    label: "Write a plugin",
    pages: [
      { id: "plugins", label: "Start", file: "plugins/start.md", description: "Make your first Conduit plugin from a template, check it and try it in the app." },
      { id: "plugins/manifest", label: "Manifest", file: "plugins/manifest.md", description: "Every field of plugin.json: level, permissions, panels and what else a plugin can add." },
      { id: "plugins/panels", label: "Panels", file: "plugins/panels.md", description: "Draw a panel with Conduit components or your own page, and call Conduit from it." },
      { id: "plugins/viewers", label: "Viewers", file: "plugins/viewers.md", description: "Show a type of file in the editor and in the chat with your own page." },
      { id: "plugins/process", label: "Process and tools", file: "plugins/process.md", description: "Run your own process or an MCP server, give tools to agents and save connections." },
      { id: "plugins/events", label: "Events and requests", file: "plugins/events.md", description: "Hear what happens in Conduit, ask it to do something and start agents." },
      { id: "plugins/languages", label: "Languages", file: "plugins/languages.md", description: "Add colors and a language server for a type of file to the editor." },
      { id: "plugins/publish", label: "Publish", file: "plugins/publish.md", description: "Share a plugin as a Git repository, make versions and send updates." },
      { id: "plugins/types", label: "Components and types", description: "All components, hooks, commands and icons that a Conduit plugin can use, with their types." },
    ],
  },
  {
    label: "Work on Conduit",
    pages: [{ id: "releasing", label: "Releasing", file: "RELEASE.md", description: "How a new version of Conduit is built, signed and published." }],
  },
];
