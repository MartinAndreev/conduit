import type { PluginPanelDTO, PluginRendererDTO, PluginRuntimeSnapshotDTO, PluginTabId } from '@/shared/api/types';

export interface PluginTab {
  id: PluginTabId;
  plugin: PluginRuntimeSnapshotDTO;
  panel: PluginPanelDTO;
}

export interface PluginRenderer {
  plugin: PluginRuntimeSnapshotDTO;
  renderer: PluginRendererDTO;
}

export function isPluginTab(id: string): id is PluginTabId {
  return id.startsWith('plugin:');
}

export function pluginTabId(pluginId: string, panelId: string): PluginTabId {
  return `plugin:${pluginId}/${panelId}`;
}

/** A plugin may be used only when it is turned on and also approved. */
export function isUsable(plugin: PluginRuntimeSnapshotDTO): boolean {
  return plugin.enabled && plugin.trusted;
}

/**
 * The tabs of the plugins that may be used. The active tab stays also when its plugin is turned off meanwhile, so
 * that the panel can say what happened instead of disappearing.
 */
export function pluginTabs(
  plugins: PluginRuntimeSnapshotDTO[],
  location: PluginPanelDTO['location'],
  activeId?: string,
): PluginTab[] {
  return plugins.flatMap((plugin) =>
    (plugin.manifest.contributes.panels ?? [])
      .filter((panel) => panel.location === location)
      .map((panel) => ({ id: pluginTabId(plugin.id, panel.id), plugin, panel }))
      .filter((tab) => isUsable(plugin) || tab.id === activeId),
  );
}

export function findPluginTab(plugins: PluginRuntimeSnapshotDTO[], id: string): PluginTab | undefined {
  return [...pluginTabs(plugins, 'center', id), ...pluginTabs(plugins, 'right', id)].find((tab) => tab.id === id);
}

function handlesName(renderer: PluginRendererDTO, fileName: string): boolean {
  const name = fileName.toLowerCase();
  return (renderer.extensions ?? []).some((extension) => name.endsWith(extension.toLowerCase()));
}

/** The renderers for a file, also of plugins that are turned off. */
function matchingRenderers(plugins: PluginRuntimeSnapshotDTO[], fileName: string, kind?: string): PluginRenderer[] {
  return plugins
    .flatMap((plugin) => (plugin.manifest.contributes.renderers ?? []).map((renderer) => ({ plugin, renderer })))
    .filter(({ renderer }) => handlesName(renderer, fileName))
    .sort((a, b) => Number(b.renderer.kind === kind) - Number(a.renderer.kind === kind));
}

/** `kind`, like `model3d`, only puts the renderers of this kind first. The file name decides who can show it. */
export function findRenderers(plugins: PluginRuntimeSnapshotDTO[], fileName: string, kind?: string): PluginRenderer[] {
  return matchingRenderers(plugins, fileName, kind).filter(({ plugin }) => isUsable(plugin));
}

/** A plugin that could show the file, but is turned off or waits for approval. */
export function findUnusableRenderer(
  plugins: PluginRuntimeSnapshotDTO[],
  fileName: string,
  kind?: string,
): PluginRenderer | undefined {
  return matchingRenderers(plugins, fileName, kind).find(({ plugin }) => !isUsable(plugin));
}
