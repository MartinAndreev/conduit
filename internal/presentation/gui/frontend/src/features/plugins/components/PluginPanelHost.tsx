import { useState, type ReactNode } from 'react';
import { CircleAlert, Hourglass, Plug, RotateCw } from 'lucide-react';
import type { Locale } from '@/shared/api/types';
import { t } from '@/shared/lib/i18n';
import { cn } from '@/shared/lib/utils';
import { Button } from '@/shared/ui/button';
import { Callout } from '@/shared/ui/callout';
import { EmptyState } from '@/shared/ui/empty-state';
import { LoadingState } from '@/shared/ui/spinner';
import { usePluginPanel, type UsePluginPanelOptions } from '../hooks/usePluginPanel';
import type { PanelFailure, PanelState } from '../model/panelState';
import { PanelPromptDialog } from './PanelPromptDialog';
import { PluginPanelLogButton, PluginPanelLogView } from './PluginPanelLog';
import { PluginTree } from './PluginTree';

export interface PluginPanelHostProps extends UsePluginPanelOptions {
  /** Opens the plugins in Settings, where a plugin is turned on and approved. */
  onOpenSettings?: () => void;
  /** Shown beside an error, like a button for the file that could not be shown. */
  fallback?: ReactNode;
}

/** One panel or renderer of a plugin, with everything that can happen to it. */
export function PluginPanelHost({ onOpenSettings, fallback, ...options }: PluginPanelHostProps) {
  const { plugin, target, locale, visible } = options;
  const { state, usable, log, restart, onFrameLoad, emit, openLink, answer, dismissProblem, crash } = usePluginPanel(options);
  const [logOpen, setLogOpen] = useState(false);
  const { frame, tree, problem } = state;

  if (!usable) {
    const waits = plugin.enabled || plugin.approval.kind === 'required';
    return (
      <Centered>
        <EmptyState
          icon={<Plug />}
          title={t(locale, waits ? 'plugins.panel.waits' : 'plugins.panel.off', { name: plugin.name })}
          action={
            <div className="flex flex-wrap justify-center gap-2">
              {onOpenSettings && (
                <Button size="sm" onClick={onOpenSettings}>
                  {t(locale, 'plugins.panel.openSettings')}
                </Button>
              )}
              {fallback}
            </div>
          }
        >
          {t(locale, waits ? 'plugins.panel.waitsText' : 'plugins.panel.offText')}
        </EmptyState>
      </Centered>
    );
  }

  const isPage = frame?.kind === 'html';
  const loading = state.phase !== 'failed' && (isPage ? state.phase !== 'ready' : !tree);
  const [prompt] = state.prompts;
  return (
    <section aria-label={target.title} className="flex h-full min-h-0 min-w-0 flex-col bg-background text-foreground">
      {problem && (
        <Callout
          tone="danger"
          variant="banner"
          title={t(locale, 'plugins.panel.problem')}
          action={
            <Button size="sm" variant="outline" onClick={restart}>
              <RotateCw className="h-3 w-3" />
              {t(locale, 'plugins.panel.restart')}
            </Button>
          }
          onDismiss={dismissProblem}
        >
          <ErrorText message={problem.message} stack={problem.stack} />
        </Callout>
      )}
      {(state.tooBig || tree?.cut) && (
        <Callout tone="warning" variant="banner">
          {t(locale, state.tooBig ? 'plugins.panel.tooBig' : 'plugins.panel.cut')}
        </Callout>
      )}
      <div className="relative min-h-0 flex-1 overflow-hidden">
        {frame && (
          <iframe
            key={`frame-${frame.sessionId}`}
            title={target.title}
            src={frame.url}
            sandbox="allow-scripts"
            referrerPolicy="no-referrer"
            onLoad={(event) => void onFrameLoad(event.currentTarget)}
            // The frame of a `components` panel only runs its code. What it draws is the tree below.
            aria-hidden={isPage ? undefined : true}
            tabIndex={isPage ? undefined : -1}
            className={cn(
              'border-0 bg-transparent',
              isPage ? 'block h-full w-full' : 'pointer-events-none absolute left-0 top-0 h-px w-px opacity-0',
            )}
          />
        )}
        {tree && (
          <PluginTree
            key={`tree-${frame?.sessionId}`}
            root={tree.root}
            pluginName={plugin.name}
            locale={locale}
            visible={visible}
            emit={emit}
            openLink={openLink}
            onError={crash}
          />
        )}
        {loading && (
          <div className="absolute inset-0 flex items-center justify-center bg-background">
            <LoadingState>{t(locale, 'plugins.panel.loading', { name: target.title })}</LoadingState>
          </div>
        )}
        {state.failure && <Failure failure={state.failure} locale={locale} onRestart={restart} fallback={fallback} />}
        {!logOpen && <PluginPanelLogButton log={log} locale={locale} onOpen={() => setLogOpen(true)} />}
      </div>
      {logOpen && (
        <PluginPanelLogView log={log} locale={locale} onClose={() => setLogOpen(false)} onRestart={restart} />
      )}
      {prompt && visible && (
        <PanelPromptDialog
          key={prompt.id}
          prompt={prompt}
          pluginName={plugin.name}
          locale={locale}
          onAnswer={answer}
        />
      )}
    </section>
  );
}

function Centered({ children }: { children: ReactNode }) {
  return <div className="flex h-full min-h-0 items-center justify-center overflow-auto bg-background text-foreground">{children}</div>;
}

/** Nothing was running yet, so there is nothing to start again. */
const REFUSED = new Set<PanelFailure>(['not_opened', 'no_input']);

function Failure({
  failure,
  locale,
  onRestart,
  fallback,
}: {
  failure: NonNullable<PanelState['failure']>;
  locale: Locale;
  onRestart: () => void;
  fallback?: ReactNode;
}) {
  return (
    <Centered>
      <div role="alert" className="min-w-0 max-w-full">
        <EmptyState
          icon={failure.reason === 'unresponsive' ? <Hourglass /> : <CircleAlert />}
          title={t(locale, `plugins.failure.${failure.reason}`)}
          action={
            <div className="flex flex-wrap justify-center gap-2">
              <Button size="sm" variant="outline" onClick={onRestart}>
                <RotateCw className="h-3 w-3" />
                {t(locale, REFUSED.has(failure.reason) ? 'plugins.panel.retry' : 'plugins.panel.restart')}
              </Button>
              {fallback}
            </div>
          }
        >
          {failure.message && <ErrorText message={failure.message} stack={failure.stack} />}
        </EmptyState>
      </div>
    </Centered>
  );
}

function ErrorText({ message, stack }: { message: string; stack?: string }) {
  return (
    <>
      <p className="[overflow-wrap:anywhere]">{message}</p>
      {stack && stack !== message && (
        <pre className="mt-1 max-h-40 max-w-full select-text overflow-auto rounded-md border border-border/60 bg-background/60 p-2 text-left font-mono text-[10.5px] text-muted-foreground">
          {stack}
        </pre>
      )}
    </>
  );
}
