import { useEffect, useRef } from 'react';
import { useQuery } from '@tanstack/react-query';
import { DaemonAPIError, type DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import { LanguageLoadError } from '@/shared/lib/code-languages';
import { setPluginLanguages, setPluginServers } from '@/features/editor';
import { createPluginsQueries } from '../api/queries';
import { editorLanguages, editorServersState } from '../model/editorSupport';

/** Gives the languages and the language servers of the plugins in use to the editor. Use it once, in the app. */
export function usePluginEditorSupport(transport: DaemonTransport | null) {
  // A language can be opened long after it was added, when the daemon has another address.
  const transportRef = useRef(transport);
  transportRef.current = transport;

  const { data } = useQuery({
    queryKey: daemonKeys.plugins(),
    queryFn: () => createPluginsQueries(transport!).listPlugins(),
    enabled: Boolean(transport),
    staleTime: 10_000,
  });

  useEffect(() => {
    if (!data) return;
    const loadGrammar = async (pluginId: string, languageId: string) => {
      if (!transportRef.current) throw new Error('Daemon unavailable');
      try {
        return (await createPluginsQueries(transportRef.current).getGrammar(pluginId, languageId)).grammar;
      } catch (error) {
        if (error instanceof DaemonAPIError && error.code === 'grammar_too_large') throw new LanguageLoadError('too_large');
        throw error;
      }
    };
    setPluginLanguages(editorLanguages(data.plugins, loadGrammar));
    setPluginServers(editorServersState(data.plugins));
  }, [data]);
}
