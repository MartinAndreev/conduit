import { Pencil, Plus, Trash2 } from 'lucide-react';
import type { DaemonTransport } from '@/shared/api/http';
import type { Locale, PluginConnectionDTO, PluginConnectionsSpecDTO, PluginRuntimeSnapshotDTO } from '@/shared/api/types';
import { t } from '@/shared/lib/i18n';
import { Badge, type BadgeProps } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { Callout } from '@/shared/ui/callout';
import { ConfirmDialog } from '@/shared/ui/confirm-dialog';
import { EmptyState } from '@/shared/ui/empty-state';
import { Spinner } from '@/shared/ui/spinner';
import { Switch } from '@/shared/ui/switch';
import { usePluginConnections } from '../hooks/usePluginConnections';
import { PluginConnectionDialog } from './PluginConnectionDialog';

export interface PluginConnectionsProps {
  transport: DaemonTransport;
  plugin: Pick<PluginRuntimeSnapshotDTO, 'id' | 'name'>;
  spec: PluginConnectionsSpecDTO;
  locale: Locale;
}

const STATE_VARIANT: Record<PluginConnectionDTO['state'], BadgeProps['variant']> = {
  closed: 'outline',
  opening: 'secondary',
  open: 'success',
  failed: 'destructive',
};

export function PluginConnections({ transport, plugin, spec, locale }: PluginConnectionsProps) {
  const text = (key: string, values?: Record<string, string>) => t(locale, `plugins.${key}`, values);
  const view = usePluginConnections(transport, plugin.id, spec);
  const { dialog } = view;

  return (
    <section className="space-y-2">
      <div className="flex items-center justify-between gap-2">
        <h4 className="font-medium text-foreground">{text('connections.title')}</h4>
        <Button size="sm" variant="outline" onClick={() => view.openEditor()}>
          <Plus className="h-3 w-3" />
          <span>{text('connections.add')}</span>
        </Button>
      </div>

      {view.loadError ? (
        <Callout tone="danger">{text('connections.failed', { error: view.loadError.message })}</Callout>
      ) : view.loading ? (
        <Spinner size="sm" />
      ) : view.connections.length === 0 ? (
        <EmptyState bordered>{text('connections.none')}</EmptyState>
      ) : (
        <ul className="divide-y divide-border/70 rounded-lg border border-border/70">
          {view.connections.map((connection) => {
            const { id, name, state, error } = connection;
            const writes = connection.access === 'write';
            return (
              <li key={id} className="space-y-1.5 px-3 py-2">
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className="min-w-0 break-words font-medium text-foreground">{name}</span>
                  <Badge variant={STATE_VARIANT[state]}>{text(`connections.state.${state}`)}</Badge>
                  <Badge variant={writes ? 'warning' : 'secondary'}>
                    {text(writes ? 'connections.writes' : 'connections.reads')}
                  </Badge>
                  <div className="ml-auto flex items-center gap-1">
                    {(spec.allow_write_toggle || writes) && (
                      <Switch
                        checked={writes}
                        disabled={view.changingAccess}
                        aria-label={text('connections.allowWrite', { name })}
                        // A failure is told by the error toast of mutations.
                        onCheckedChange={(on) =>
                          on
                            ? view.dispatch({ type: 'ask_write', connection })
                            : void view.setAccess(id, 'read').catch(() => {})
                        }
                      />
                    )}
                    <Button
                      size="icon-sm"
                      variant="ghost"
                      aria-label={text('connections.edit', { name })}
                      onClick={() => view.openEditor(connection)}
                    >
                      <Pencil className="h-3.5 w-3.5" />
                    </Button>
                    <Button
                      size="icon-sm"
                      variant="ghost"
                      aria-label={text('connections.delete', { name })}
                      onClick={() => view.dispatch({ type: 'ask_delete', connection })}
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </Button>
                  </div>
                </div>
                {error && <p className="break-words text-destructive">{error}</p>}
              </li>
            );
          })}
        </ul>
      )}

      {dialog?.kind === 'edit' && (
        <PluginConnectionDialog
          pluginName={plugin.name}
          spec={spec}
          connection={dialog.connection}
          draft={dialog.draft}
          problems={view.problems}
          error={view.saveError?.message}
          pending={view.saving}
          locale={locale}
          dispatch={view.dispatch}
          onSave={view.save}
          onClose={view.close}
        />
      )}
      {dialog?.kind === 'write' && (
        <ConfirmDialog
          open
          destructive
          title={text('connections.writeTitle', { plugin: plugin.name, name: dialog.connection.name })}
          description={`${text('connections.writeText')} ${text('connections.writeWho')}`}
          confirmLabel={text('connections.writeConfirm')}
          cancelLabel={text('cancel')}
          onConfirm={() => view.setAccess(dialog.connection.id, 'write')}
          onClose={view.close}
        />
      )}
      {dialog?.kind === 'delete' && (
        <ConfirmDialog
          open
          destructive
          title={text('connections.deleteTitle', { name: dialog.connection.name })}
          description={text('connections.deleteText')}
          confirmLabel={text('connections.deleteConfirm')}
          cancelLabel={text('cancel')}
          onConfirm={() => view.remove(dialog.connection.id)}
          onClose={view.close}
        />
      )}
    </section>
  );
}
