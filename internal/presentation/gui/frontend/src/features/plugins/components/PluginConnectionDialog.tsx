import type { Dispatch } from 'react';
import type { Locale, PluginConnectionDTO, PluginConnectionFieldDTO, PluginConnectionsSpecDTO } from '@/shared/api/types';
import { t } from '@/shared/lib/i18n';
import { Button } from '@/shared/ui/button';
import { Callout } from '@/shared/ui/callout';
import {
  Dialog,
  DialogCloseButton,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Field } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { Spinner } from '@/shared/ui/spinner';
import { Switch } from '@/shared/ui/switch';
import {
  NAME,
  visibleFields,
  type ConnectionDialogAction,
  type ConnectionDraft,
  type ConnectionProblem,
} from '../model/connections';

export interface PluginConnectionDialogProps {
  pluginName: string;
  spec: PluginConnectionsSpecDTO;
  /** The connection that is changed, or null for a new one. */
  connection: PluginConnectionDTO | null;
  draft: ConnectionDraft;
  problems: Record<string, ConnectionProblem>;
  /** What the daemon answered when it refused to save. */
  error?: string;
  pending?: boolean;
  locale: Locale;
  dispatch: Dispatch<ConnectionDialogAction>;
  onSave: () => void;
  onClose: () => void;
}

/** The value of "Not set". The daemon refuses options with a line break, so none is equal to it. */
const NOT_SET = '\n';

export function PluginConnectionDialog({
  pluginName,
  spec,
  connection,
  draft,
  problems,
  error,
  pending = false,
  locale,
  dispatch,
  onSave,
  onClose,
}: PluginConnectionDialogProps) {
  const text = (key: string, values?: Record<string, string>) => t(locale, `plugins.${key}`, values);
  const problem = (id: string) => problems[id] && text(`connections.problem.${problems[id]}`);
  const labelOf = (field: PluginConnectionFieldDTO) =>
    field.required || field.type === 'boolean'
      ? field.label
      : text('connections.optional', { label: field.label });

  const renderField = (field: PluginConnectionFieldDTO) => {
    const { id, type } = field;
    const common = { label: labelOf(field), hint: field.hint, error: problem(id) };
    if (type === 'secret') {
      const secret = draft.secrets[id];
      const saved = connection?.secret_fields?.includes(id) ?? false;
      const removed = saved && secret === '';
      const setSecret = (value?: string) => dispatch({ type: 'set_secret', id, value });
      return (
        <Field
          key={id}
          {...common}
          hint={[
            field.hint,
            text(removed ? 'connections.secretRemoved' : saved ? 'connections.secretSaved' : 'connections.secretHint'),
          ]
            .filter(Boolean)
            .join(' ')}
          action={
            saved && !field.required ? (
              <Button
                type="button"
                size="sm"
                variant="ghost"
                aria-label={`${text(removed ? 'connections.secretKeep' : 'connections.secretRemove')}: ${field.label}`}
                onClick={() => setSecret(removed ? undefined : '')}
              >
                {text(removed ? 'connections.secretKeep' : 'connections.secretRemove')}
              </Button>
            ) : undefined
          }
        >
          <Input
            type="password"
            autoComplete="new-password"
            value={secret ?? ''}
            disabled={removed}
            onChange={(event) => setSecret(event.target.value || undefined)}
            // The browser drops the line breaks of a pasted key, and the key stops working.
            onPaste={(event) => {
              const pasted = event.clipboardData.getData('text');
              if (!pasted.trim().includes('\n')) return;
              event.preventDefault();
              setSecret(pasted);
            }}
          />
        </Field>
      );
    }
    const value = draft.values[id];
    const setValue = (next: string | boolean) => dispatch({ type: 'set_value', id, value: next });
    if (typeof value === 'boolean') {
      return (
        <Field key={id} {...common} group>
          <Switch checked={value} onCheckedChange={setValue} aria-label={field.label} />
        </Field>
      );
    }
    if (type === 'select') {
      return (
        <Field key={id} {...common}>
          <Select value={value} onValueChange={(next) => setValue(next === NOT_SET ? '' : next)}>
            <SelectTrigger>
              <SelectValue placeholder={text('connections.notSet')} />
            </SelectTrigger>
            <SelectContent>
              {!field.required && <SelectItem value={NOT_SET}>{text('connections.notSet')}</SelectItem>}
              {field.options?.map((option) => (
                <SelectItem key={option.value} value={option.value}>
                  {option.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
      );
    }
    return (
      <Field key={id} {...common}>
        <Input
          value={value}
          inputMode={type === 'number' ? 'decimal' : undefined}
          autoComplete="off"
          autoCapitalize="off"
          spellCheck={false}
          onChange={(event) => setValue(event.target.value)}
        />
      </Field>
    );
  };

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent size="lg" dismissible={!pending} className="max-h-[85vh] overflow-hidden">
        <DialogHeader>
          <DialogTitle>
            {connection
              ? text('connections.edit', { name: connection.name })
              : text('connections.newTitle', { plugin: pluginName })}
          </DialogTitle>
          <DialogCloseButton label={text('close')} disabled={pending} />
        </DialogHeader>
        <form
          className="flex min-h-0 flex-1 flex-col"
          onSubmit={(event) => {
            event.preventDefault();
            onSave();
          }}
        >
          <div className="min-h-0 flex-1 space-y-3 overflow-y-auto px-5 py-4">
            <DialogDescription>
              {text(
                !connection
                  ? 'connections.startsReadOnly'
                  : connection.access === 'write'
                    ? 'connections.editWrites'
                    : 'connections.reads',
              )}
            </DialogDescription>
            {error && <Callout tone="danger">{error}</Callout>}
            <Field label={text('connections.name')} hint={text('connections.nameHint')} error={problem(NAME)}>
              <Input
                value={draft.name}
                autoComplete="off"
                onChange={(event) => dispatch({ type: 'set_name', name: event.target.value })}
              />
            </Field>
            {visibleFields(spec, draft).map(renderField)}
          </div>
          <DialogFooter className="border-t border-border px-5 py-3">
            <Button type="button" size="sm" variant="ghost" onClick={onClose} disabled={pending}>
              {text('cancel')}
            </Button>
            <Button type="submit" size="sm" disabled={pending}>
              {pending && <Spinner size="sm" />}
              {text('connections.save')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
