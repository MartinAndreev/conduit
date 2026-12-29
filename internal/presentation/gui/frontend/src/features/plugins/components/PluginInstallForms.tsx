import type { FormEvent, ReactNode } from 'react';
import type { Locale } from '@/shared/api/types';
import { t } from '@/shared/lib/i18n';
import { Button } from '@/shared/ui/button';
import { Card } from '@/shared/ui/card';
import { Field } from '@/shared/ui/field';
import { Input } from '@/shared/ui/input';
import { Spinner } from '@/shared/ui/spinner';

interface FormProps {
  locale: Locale;
  /** The daemon works on this form. */
  pending?: boolean;
  /** Another action is running. */
  disabled?: boolean;
  onSubmit: () => void;
  onClose: () => void;
}

export interface PluginAddressFormProps extends FormProps {
  address: string;
  version: string;
  onEdit: (field: 'address' | 'version', value: string) => void;
}

export function PluginAddressForm({ locale, address, version, pending = false, disabled = false, onEdit, onSubmit, onClose }: PluginAddressFormProps) {
  const text = (key: string) => t(locale, `plugins.${key}`);
  return (
    <InstallCard title={text('install.title')} onSubmit={submit(onSubmit, !address.trim() || pending || disabled)}>
      <div className="grid gap-3 sm:grid-cols-[2fr_1fr]">
        <Field label={text('install.address')} hint={text('install.addressHint')}>
          <Input
            autoFocus
            spellCheck={false}
            autoCapitalize="none"
            autoComplete="off"
            placeholder="https://github.com/…"
            value={address}
            disabled={pending}
            onChange={(event) => onEdit('address', event.target.value)}
          />
        </Field>
        <Field label={text('install.version')} hint={text('install.versionHint')}>
          <Input
            spellCheck={false}
            autoCapitalize="none"
            autoComplete="off"
            value={version}
            disabled={pending}
            onChange={(event) => onEdit('version', event.target.value)}
          />
        </Field>
      </div>
      <div className="flex items-center justify-end gap-2">
        {pending && (
          <span role="status" className="flex-1 text-[11px] text-muted-foreground">
            {text('install.fetching')}
          </span>
        )}
        <Button size="sm" variant="ghost" type="button" onClick={onClose} disabled={pending}>
          {text('cancel')}
        </Button>
        <Button size="sm" type="submit" disabled={!address.trim() || pending || disabled}>
          {pending && <Spinner size="sm" />}
          {text('install.fetch')}
        </Button>
      </div>
    </InstallCard>
  );
}

export interface PluginFolderFormProps extends FormProps {
  folder: string;
  onEdit: (folder: string) => void;
  /** Opens the folder window of the system. A browser has none. */
  onBrowse?: () => void;
}

export function PluginFolderForm({ locale, folder, pending = false, disabled = false, onEdit, onBrowse, onSubmit, onClose }: PluginFolderFormProps) {
  const text = (key: string) => t(locale, `plugins.${key}`);
  return (
    <InstallCard title={text('dev.title')} onSubmit={submit(onSubmit, !folder.trim() || pending || disabled)}>
      <Field
        label={text('dev.folder')}
        hint={text('dev.folderHint')}
        action={
          onBrowse && (
            <Button size="sm" variant="ghost" type="button" onClick={onBrowse} disabled={pending}>
              {text('dev.browse')}
            </Button>
          )
        }
      >
        <Input
          autoFocus
          spellCheck={false}
          autoCapitalize="none"
          autoComplete="off"
          value={folder}
          disabled={pending}
          onChange={(event) => onEdit(event.target.value)}
        />
      </Field>
      <div className="flex justify-end gap-2">
        <Button size="sm" variant="ghost" type="button" onClick={onClose} disabled={pending}>
          {text('cancel')}
        </Button>
        <Button size="sm" type="submit" disabled={!folder.trim() || pending || disabled}>
          {pending && <Spinner size="sm" />}
          {text('dev.link')}
        </Button>
      </div>
    </InstallCard>
  );
}

function submit(action: () => void, blocked: boolean) {
  return (event: FormEvent) => {
    event.preventDefault();
    if (!blocked) action();
  };
}

function InstallCard({ title, onSubmit, children }: { title: string; onSubmit: (event: FormEvent) => void; children: ReactNode }) {
  return (
    <Card asChild padding="md">
      <form aria-label={title} onSubmit={onSubmit} className="space-y-3">
        <h3 className="text-xs font-semibold text-foreground">{title}</h3>
        {children}
      </form>
    </Card>
  );
}
