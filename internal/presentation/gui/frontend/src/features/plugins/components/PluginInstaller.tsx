import { Download, FolderCode, RefreshCw } from 'lucide-react';
import type { Locale } from '@/shared/api/types';
import { t } from '@/shared/lib/i18n';
import { Button } from '@/shared/ui/button';
import { Callout } from '@/shared/ui/callout';
import { Checkbox } from '@/shared/ui/checkbox';
import { ConfirmDialog } from '@/shared/ui/confirm-dialog';
import { Spinner } from '@/shared/ui/spinner';
import type { PluginInstallerController } from '../hooks/usePluginInstaller';
import { reviewOf } from '../model/installer';
import { PluginApprovalDialog } from './PluginApprovalDialog';
import { PluginAddressForm, PluginFolderForm } from './PluginInstallForms';
import { PluginProblemNote } from './PluginProblemNote';

export interface PluginInstallerProps {
  installer: PluginInstallerController;
  locale: Locale;
}

/** The part of Settings that brings plugins in: from Git or from the folder of an author. */
export function PluginInstaller({ installer, locale }: PluginInstallerProps) {
  const { state, dispatch, ready, busy, isRunning } = installer;
  const text = (key: string, values?: Record<string, string>) => t(locale, `plugins.${key}`, values);
  const pickFolder = typeof window === 'undefined' ? undefined : window.go?.main?.App?.PickDirectory;
  const checking = isRunning('check');

  return (
    <div className="space-y-2.5">
      <div className="flex flex-wrap items-center gap-1.5">
        <Button
          size="sm"
          variant="outline"
          aria-expanded={state.form === 'address'}
          disabled={!ready || busy}
          onClick={() => dispatch({ type: 'toggle_form', form: 'address' })}
        >
          <Download className="h-3 w-3" />
          {text('install.open')}
        </Button>
        <Button size="sm" variant="outline" disabled={!ready || busy} onClick={installer.checkUpdates}>
          {checking ? <Spinner size="sm" /> : <RefreshCw className="h-3 w-3" />}
          {text(checking ? 'updates.checking' : 'updates.check')}
        </Button>
        <Button
          size="sm"
          variant="ghost"
          aria-expanded={state.form === 'folder'}
          disabled={!ready || busy}
          onClick={() => dispatch({ type: 'toggle_form', form: 'folder' })}
        >
          <FolderCode className="h-3 w-3" />
          {text('dev.open')}
        </Button>
      </div>

      {state.form === 'address' && (
        <PluginAddressForm
          locale={locale}
          address={state.address}
          version={state.version}
          pending={isRunning('preview')}
          disabled={!ready || busy}
          onEdit={(field, value) => dispatch({ type: 'edit', field, value })}
          onSubmit={installer.preview}
          onClose={() => dispatch({ type: 'toggle_form', form: 'address' })}
        />
      )}
      {state.form === 'folder' && (
        <PluginFolderForm
          locale={locale}
          folder={state.folder}
          pending={isRunning('link')}
          disabled={!ready || busy}
          onEdit={(value) => dispatch({ type: 'edit', field: 'folder', value })}
          onBrowse={
            pickFolder &&
            (() =>
              void pickFolder().then(
                (value) => value && dispatch({ type: 'edit', field: 'folder', value }),
                () => {},
              ))
          }
          onSubmit={installer.link}
          onClose={() => dispatch({ type: 'toggle_form', form: 'folder' })}
        />
      )}
      {state.problem && <PluginProblemNote problem={state.problem} onDismiss={() => dispatch({ type: 'dismiss' })} />}
      {state.notice && (
        <Callout tone="success" onDismiss={() => dispatch({ type: 'dismiss' })}>
          {state.notice}
        </Callout>
      )}

      {state.staged && (
        <PluginApprovalDialog
          plugin={reviewOf(state.staged.preview)}
          installing
          locale={locale}
          pending={isRunning('install')}
          onApprove={installer.install}
          onClose={installer.cancelInstall}
        />
      )}
      {state.reviewing && (
        <PluginApprovalDialog
          plugin={reviewOf(state.reviewing.preview, state.reviewing.plugin.enabled)}
          locale={locale}
          pending={isRunning('approve_update')}
          onApprove={installer.approveUpdate}
          onClose={() => dispatch({ type: 'close_review' })}
        />
      )}
      <ConfirmDialog
        open={state.removing !== null}
        title={text('remove.title', { name: state.removing?.name ?? '' })}
        description={
          <>
            {text(state.removing?.source === 'dev' ? 'remove.devText' : 'remove.text')}
            <label className="mt-3 flex cursor-pointer items-center gap-2 text-foreground">
              <Checkbox
                checked={state.deleteData}
                onCheckedChange={(checked) => dispatch({ type: 'set_delete_data', value: checked === true })}
              />
              {text('remove.data')}
            </label>
          </>
        }
        confirmLabel={text('remove')}
        cancelLabel={text('cancel')}
        destructive
        onConfirm={installer.remove}
        onClose={() => dispatch({ type: 'close_remove' })}
      />
    </div>
  );
}
