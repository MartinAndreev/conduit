import type { DaemonTransport } from '@/shared/api/http';
import type { Locale, PluginRuntimeSnapshotDTO } from '@/shared/api/types';
import { t } from '@/shared/lib/i18n';
import { Button } from '@/shared/ui/button';
import { KeyValue } from '@/shared/ui/key-value';
import { usePluginLogs } from '../hooks/usePluginLogs';
import { releaseLabel } from '../model/installer';
import { PluginDevelopmentLogs } from './PluginDevelopmentLogs';

export interface PluginSourceDetailsProps {
  plugin: PluginRuntimeSnapshotDTO;
  transport: DaemonTransport | null;
  locale: Locale;
  disabled?: boolean;
  onRemove: () => void;
}

/** Where a plugin comes from, with the way to remove it. */
export function PluginSourceDetails({ plugin, transport, locale, disabled = false, onRemove }: PluginSourceDetailsProps) {
  const text = (key: string, values?: Record<string, string>) => t(locale, `plugins.${key}`, values);
  const { origin } = plugin.approval;
  if (plugin.builtin) return null;
  return (
    <>
      <KeyValue
        items={[
          { label: text('origin'), value: text(`origin.${origin.kind}`, { where: origin.repository ?? origin.path ?? '' }) },
          ...(origin.commit
            ? [{ label: text('commit'), value: releaseLabel(origin), copyText: origin.commit }]
            : []),
          ...(plugin.development
            ? []
            : [{ label: text('folder'), value: plugin.manifest_path?.replace(/[\\/]plugin\.json$/, '') }]),
        ]}
      />
      {plugin.development && <LiveLogs plugin={plugin} transport={transport} locale={locale} />}
      {plugin.source !== 'workspace' && (
        <Button
          size="sm"
          variant="outline"
          onClick={onRemove}
          disabled={disabled}
          aria-label={`${text('remove')} ${plugin.name}`}
        >
          {text('remove')}
        </Button>
      )}
    </>
  );
}

function LiveLogs({ plugin, transport, locale }: Pick<PluginSourceDetailsProps, 'plugin' | 'transport' | 'locale'>) {
  const logs = usePluginLogs(transport, plugin.id);
  const development = logs?.development ?? plugin.development;
  return development ? (
    <PluginDevelopmentLogs development={development} output={logs?.output ?? plugin.stderr_tail} locale={locale} />
  ) : null;
}
