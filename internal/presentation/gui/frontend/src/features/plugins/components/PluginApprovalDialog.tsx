import type { Locale, PluginApprovalChangeDTO } from '@/shared/api/types';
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
import { KeyValue } from '@/shared/ui/key-value';
import { Spinner } from '@/shared/ui/spinner';
import { approvalRisks, type ReviewedPlugin } from '../model/installer';
import { PluginAccessSummary } from './PluginAccessSummary';

export interface PluginApprovalDialogProps {
  /** The plugin as it was read when the dialog opened. Its content hash is what gets approved. */
  plugin: ReviewedPlugin;
  locale: Locale;
  /** The files changed after the dialog opened, so the list below is new. */
  filesChanged?: boolean;
  /** The files are fetched but not in place, so the same step installs them. */
  installing?: boolean;
  pending?: boolean;
  onApprove: () => void;
  onClose: () => void;
}

export function PluginApprovalDialog({
  plugin,
  locale,
  filesChanged = false,
  installing = false,
  pending = false,
  onApprove,
  onClose,
}: PluginApprovalDialogProps) {
  const text = (key: string, values?: Record<string, string>) => t(locale, `plugins.${key}`, values);
  const { approval, access } = plugin;
  const ownPage = (access.renderers?.length ?? 0) > 0 || access.panels?.some((panel) => panel.kind === 'html');
  const { origin } = approval;
  const changes = approval.approved_version ? (approval.changes ?? []) : [];
  const needsApproval = approval.kind === 'required';
  const risks = approvalRisks(plugin);
  const folder = plugin.manifest_path?.replace(/[\\/]plugin\.json$/, '');

  const facts = (
    <KeyValue
      items={[
        { label: text('id'), value: plugin.id },
        { label: text('version'), value: plugin.version },
        {
          label: text('origin'),
          value: text(`origin.${origin.kind}`, { where: origin.repository ?? origin.path ?? '' }),
        },
        ...(origin.commit
          ? [{ label: text('commit'), value: [origin.tag ?? origin.branch, origin.commit].filter(Boolean).join(', ') }]
          : []),
        ...(installing ? [] : [{ label: text('folder'), value: folder }]),
      ]}
    />
  );

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent size="xl" dismissible={!pending} className="max-h-[85vh] overflow-hidden">
        <DialogHeader>
          <DialogTitle>
            {installing
              ? text('installTitle', { name: plugin.name })
              : text(approval.approved_version ? 'askAgainTitle' : 'askTitle', { name: plugin.name })}
          </DialogTitle>
          <DialogCloseButton label={text('close')} disabled={pending} />
        </DialogHeader>
        <div className="min-h-0 flex-1 space-y-4 overflow-y-auto px-5 py-4">
          {filesChanged && <Callout tone="danger">{text('filesChanged')}</Callout>}
          <DialogDescription>{text(`reason.${approval.reason}`)}</DialogDescription>
          {risks.unnamedCommit && <Callout tone="danger">{text('risk.unnamedCommit')}</Callout>}
          {risks.tagMoved && <Callout tone="danger">{text('risk.tagMoved', { tag: origin.tag ?? '' })}</Callout>}
          {/* Whether to trust an author starts with where the files come from. */}
          {installing && facts}
          {(access.processes?.length ?? 0) > 0 && (
            <Callout tone="warning" title={text('process.warningTitle')}>
              {text('process.warning')}
              {risks.keychain && <p className="mt-1.5">{text('process.keychain')}</p>}
            </Callout>
          )}
          {risks.development && <Callout tone="warning">{text('risk.development')}</Callout>}
          {risks.laterVersions && <Callout>{text('risk.git')}</Callout>}
          {(access.panels?.length ?? 0) + (access.renderers?.length ?? 0) > 0 && (
            <Callout>{text('panel.note')} {ownPage && text('panel.leak')}</Callout>
          )}
          {changes.length > 0 && (
            <section className="text-[11px]">
              <h4 className="mb-1 font-medium text-foreground">
                {text('changedSince', { version: approval.approved_version ?? '' })}
              </h4>
              <ul className="list-disc space-y-1 break-words pl-4 text-foreground/90">
                {changes.map((change) => (
                  <li key={`${change.kind} ${change.from ?? ''} ${change.to ?? ''}`}>{describeChange(change, text)}</li>
                ))}
              </ul>
            </section>
          )}
          <PluginAccessSummary access={access} locale={locale} />
          {!installing && facts}
        </div>
        <DialogFooter className="border-t border-border px-5 py-3">
          <span className="flex-1 text-[11px] text-muted-foreground">
            {installing ? text('installStarts') : text(plugin.enabled ? 'startsNow' : 'turnOnLater')}
          </span>
          <Button size="sm" variant="ghost" onClick={onClose} disabled={pending}>
            {text('cancel')}
          </Button>
          <Button size="sm" onClick={onApprove} disabled={pending || !approval.content_hash}>
            {pending && <Spinner size="sm" />}
            {installing ? text(needsApproval ? 'installAndAllow' : 'install.open') : text('allow')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function describeChange(
  { kind, from, to }: PluginApprovalChangeDTO,
  text: (key: string, values?: Record<string, string>) => string,
): string {
  const label = text(`change.${kind}`);
  const named = (value: string) => {
    if (kind === 'level') return text(`level.${value}`);
    if (kind === 'write_connections') return text('change.writeOffered');
    if (kind === 'event') return text(`event.${value}`);
    return kind === 'permission' ? text(`permission.${value}`) : value;
  };
  if (kind === 'tool_now_reads' || kind === 'method_now_reads') return `${label}: ${to}`;
  if (from && to) return `${label}: ${named(from)} → ${named(to)}`;
  if (to) return `${label}. ${text('change.added', { value: named(to) })}`;
  if (from) return `${label}. ${text('change.removed', { value: named(from) })}`;
  return label;
}
