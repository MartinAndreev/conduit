import type { PluginRuntimeSnapshotDTO } from '@/shared/api/types';

export interface PluginContribution {
  kind: 'pm' | 'git_host' | 'process' | 'languages' | 'servers' | 'panels' | 'renderers' | 'tools';
  count: number;
}

/** What the plugin adds to Conduit, in the order in which it is shown. */
export function pluginContributions(plugin: PluginRuntimeSnapshotDTO): PluginContribution[] {
  const { backend, contributes } = plugin.manifest;
  const capabilities = backend?.capabilities ?? [];
  const all: PluginContribution[] = [
    { kind: 'pm', count: capabilities.includes('pm') ? 1 : 0 },
    { kind: 'git_host', count: capabilities.includes('git_host') ? 1 : 0 },
    { kind: 'process', count: backend && backend.transport !== 'builtin' ? 1 : 0 },
    { kind: 'languages', count: contributes.languages?.length ?? 0 },
    { kind: 'servers', count: contributes.language_servers?.length ?? 0 },
    { kind: 'panels', count: contributes.panels?.length ?? 0 },
    { kind: 'renderers', count: contributes.renderers?.length ?? 0 },
    { kind: 'tools', count: (contributes.tools ?? plugin.agent_tools)?.length ?? 0 },
  ];
  return all.filter((contribution) => contribution.count > 0);
}
