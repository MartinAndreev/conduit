import type { PluginRuntimeSnapshotDTO } from '@/shared/api/types';
import type { PluginLanguage } from '@/features/editor';

type LoadGrammar = (pluginId: string, languageId: string) => Promise<string>;

const inUse = (plugin: PluginRuntimeSnapshotDTO) => plugin.enabled && plugin.trusted;
const versionOf = (plugin: PluginRuntimeSnapshotDTO) => `${plugin.id}@${plugin.approval.content_hash ?? plugin.version}`;

/** The languages of the plugins in use. The keys change together with the files of a plugin. */
export function editorLanguages(plugins: PluginRuntimeSnapshotDTO[], loadGrammar: LoadGrammar): PluginLanguage[] {
  return plugins.filter(inUse).flatMap((plugin) =>
    (plugin.manifest.contributes.languages ?? []).map((language) => ({
      key: `${versionOf(plugin)}/${language.id}`,
      name: language.name,
      extensions: language.extensions ?? [],
      filenames: language.filenames ?? [],
      comments: language.comments && {
        line: language.comments.line,
        block: language.comments.block as [string, string] | undefined,
      },
      brackets: language.brackets as Array<[string, string]> | undefined,
      loadGrammar: () => loadGrammar(plugin.id, language.id),
    })),
  );
}

/** Changes whenever the language servers of the plugins in use may be different. */
export function editorServersState(plugins: PluginRuntimeSnapshotDTO[]): string {
  return plugins
    .filter((plugin) => inUse(plugin) && !plugin.builtin && plugin.manifest.contributes.language_servers?.length)
    .map(versionOf)
    .join(' ');
}
