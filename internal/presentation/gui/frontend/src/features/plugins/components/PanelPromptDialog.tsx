import { ExternalLink, Globe } from 'lucide-react';
import type { Locale } from '@/shared/api/types';
import { t } from '@/shared/lib/i18n';
import { useLinkActions } from '@/shared/lib/linkActions';
import { openExternalURL } from '@/shared/lib/openExternal';
import { Button } from '@/shared/ui/button';
import { ConfirmDialog } from '@/shared/ui/confirm-dialog';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogTitle } from '@/shared/ui/dialog';
import type { PanelPrompt } from '../model/panelState';
import { PluginOrigin } from './PluginOrigin';

export interface PanelPromptDialogProps {
  prompt: PanelPrompt;
  pluginName: string;
  locale: Locale;
  onAnswer: (id: number, ok: boolean) => void;
}

/** A question that a plugin asks through Conduit. It always says which plugin it is. */
export function PanelPromptDialog({ prompt, pluginName, locale, onAnswer }: PanelPromptDialogProps) {
  const { onOpenInConduitBrowser } = useLinkActions();
  const origin = <PluginOrigin name={pluginName} locale={locale} />;

  if (prompt.kind === 'confirm') {
    return (
      <ConfirmDialog
        open
        title={
          <>
            {origin}
            {prompt.title}
          </>
        }
        description={
          prompt.text && <span className="block max-h-80 overflow-y-auto whitespace-pre-wrap [overflow-wrap:anywhere]">{prompt.text}</span>
        }
        confirmLabel={prompt.confirmLabel || t(locale, 'plugins.panel.confirm')}
        cancelLabel={t(locale, 'plugins.cancel')}
        destructive={prompt.danger}
        onConfirm={() => onAnswer(prompt.id, true)}
        // Also called after a confirmation, when the question already has its answer.
        onClose={() => onAnswer(prompt.id, false)}
      />
    );
  }

  const open = (how: () => void) => {
    how();
    onAnswer(prompt.id, true);
  };
  return (
    <Dialog open onOpenChange={(next) => !next && onAnswer(prompt.id, false)}>
      <DialogContent size="md" className="gap-3 p-5">
        <DialogTitle>
          {origin}
          {t(locale, 'plugins.link.title')}
        </DialogTitle>
        <DialogDescription className="max-h-40 overflow-y-auto rounded-md border border-border bg-background/60 px-2.5 py-1.5 font-mono text-[11px] text-foreground [overflow-wrap:anywhere]">
          {prompt.url}
        </DialogDescription>
        <DialogFooter className="flex-wrap pt-1">
          <Button size="sm" variant="ghost" onClick={() => onAnswer(prompt.id, false)}>
            {t(locale, 'plugins.cancel')}
          </Button>
          {onOpenInConduitBrowser && (
            <Button size="sm" variant="outline" onClick={() => open(() => void onOpenInConduitBrowser(prompt.url))}>
              <Globe className="h-3.5 w-3.5" />
              {t(locale, 'plugins.link.conduit')}
            </Button>
          )}
          <Button size="sm" onClick={() => open(() => openExternalURL(prompt.url))}>
            <ExternalLink className="h-3.5 w-3.5" />
            {t(locale, 'plugins.link.system')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
