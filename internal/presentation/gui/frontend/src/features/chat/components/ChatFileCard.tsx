import { useState, type ReactNode } from 'react';
import { Download, FileCode2, FileText, Paperclip } from 'lucide-react';
import {
  findRenderers,
  findUnusableRenderer,
  PluginFileView,
  usePluginWorkbench,
  type PluginFile,
  type PluginRenderer,
} from '@/features/plugins';
import type { DaemonTransport } from '@/shared/api/http';
import type { AttachmentDTO, Locale } from '@/shared/api/types';
import { t } from '@/shared/lib/i18n';
import { resolveRelativeWorkspacePath, useLinkActions } from '@/shared/lib/linkActions';
import { Button } from '@/shared/ui/button';
import { pushErrorToast } from '@/shared/ui/toast';
import { useNearViewport } from '../hooks/useNearViewport';
import { createHeightGovernor, VISUAL_DEFAULT_HEIGHT, type FileDirective } from '../lib/visualShell';

const MAX_HEIGHT = 720;

/** A file of the project that an agent shows with `::conduit-file{…}`. */
export function ProjectFileCard({ file }: { file: FileDirective }) {
  const { plugins, locale, projectId } = usePluginWorkbench();
  const { workspaceRoots, onOpenFileInEditor } = useLinkActions();
  const path = resolveRelativeWorkspacePath(file.path, workspaceRoots);
  const inProject = Boolean(projectId && path && !path.split('/').includes('..'));
  const action = inProject && onOpenFileInEditor && (
    <Button size="sm" variant="outline" onClick={() => onOpenFileInEditor(path!)}>
      <FileCode2 className="h-3 w-3" />
      {t(locale, 'plugins.file.openInEditor')}
    </Button>
  );
  const name = file.path.split('/').pop() || file.path;
  const [renderer] = inProject ? findRenderers(plugins, name, file.kind) : [];
  if (renderer) {
    return (
      <RenderedFile title={file.title} renderer={renderer} file={{ source: 'project', path: path!, name }} action={action} />
    );
  }
  return (
    <PlainFile
      title={file.title}
      detail={file.path}
      action={action}
      unusable={inProject ? findUnusableRenderer(plugins, name, file.kind) : undefined}
      locale={locale}
    />
  );
}

/** A file that came with a message. */
export function AttachmentFileCard({
  attachment,
  transport,
}: {
  attachment: AttachmentDTO;
  transport?: DaemonTransport | null;
}) {
  const { plugins, locale } = usePluginWorkbench();
  const name = attachment.file_name;
  const sizeKb = Math.max(1, Math.round(attachment.size_bytes / 1024));
  const download = async () => {
    try {
      const blob = await transport!.fetchBlob(`/api/v1/attachments/${encodeURIComponent(attachment.id)}`);
      const url = URL.createObjectURL(blob);
      const link = document.createElement('a');
      link.href = url;
      link.download = name;
      link.click();
      // The browser reads the address only after the click is over.
      window.setTimeout(() => URL.revokeObjectURL(url), 10_000);
    } catch (error) {
      pushErrorToast(error, name);
    }
  };
  const [renderer] = transport ? findRenderers(plugins, name) : [];
  if (renderer) {
    return (
      <RenderedFile
        title={name}
        renderer={renderer}
        file={{ source: 'attachment', id: attachment.id, name }}
        action={
          <Button size="sm" variant="outline" onClick={() => void download()}>
            <Download className="h-3 w-3" />
            {t(locale, 'plugins.file.download')}
          </Button>
        }
      />
    );
  }

  const unusable = findUnusableRenderer(plugins, name);
  return (
    <span className="inline-flex flex-wrap items-center gap-1.5 rounded border border-border bg-secondary/60 px-2 py-0.5 text-[11px] text-muted-foreground">
      {attachment.media_type === 'application/pdf' || /\.md$/i.test(name) ? (
        <FileText className="h-3 w-3 text-sky-400/90" />
      ) : (
        <Paperclip className="h-3 w-3" />
      )}
      <span className="text-foreground/90 [overflow-wrap:anywhere]">{name}</span>
      <span className="font-mono text-[10px]">{sizeKb}KB</span>
      {transport && (
        <button
          type="button"
          aria-label={`${t(locale, 'plugins.file.download')}: ${name}`}
          onClick={() => void download()}
          className="cursor-pointer rounded p-0.5 hover:text-foreground focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring"
        >
          <Download className="h-3 w-3" />
        </button>
      )}
      {unusable && <NeedsPlugin name={unusable.plugin.name} locale={locale} />}
    </span>
  );
}

function NeedsPlugin({ name, locale }: { name: string; locale: Locale }) {
  const { onOpenSettings } = usePluginWorkbench();
  return (
    <span className="text-[10.5px]">
      {t(locale, 'plugins.file.needsPlugin', { name })}{' '}
      {onOpenSettings && (
        <button type="button" onClick={onOpenSettings} className="cursor-pointer text-primary hover:underline">
          {t(locale, 'plugins.panel.openSettings')}
        </button>
      )}
    </span>
  );
}

function PlainFile({
  title,
  detail,
  action,
  unusable,
  locale,
}: {
  title: string;
  detail: string;
  action: ReactNode;
  unusable?: PluginRenderer;
  locale: Locale;
}) {
  return (
    <div className="my-2 flex w-full flex-wrap items-center gap-x-3 gap-y-1.5 rounded-xl border border-border/80 bg-panel/75 px-3 py-2">
      <Paperclip className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
      <div className="min-w-0 flex-1 text-muted-foreground">
        <div className="text-xs font-medium text-foreground [overflow-wrap:anywhere]">{title}</div>
        {detail !== title && <div className="font-mono text-[10.5px] [overflow-wrap:anywhere]">{detail}</div>}
        {unusable && <NeedsPlugin name={unusable.plugin.name} locale={locale} />}
      </div>
      {action}
    </div>
  );
}

function RenderedFile({
  title,
  renderer,
  file,
  action,
}: {
  title: string;
  renderer: PluginRenderer;
  file: PluginFile;
  action: ReactNode;
}) {
  const { ref, near } = useNearViewport<HTMLDivElement>();
  const [height, setHeight] = useState(VISUAL_DEFAULT_HEIGHT);
  const [governor] = useState(createHeightGovernor);
  return (
    <div ref={ref} className="my-2 w-full overflow-hidden rounded-xl border border-border/80 bg-panel/75 shadow-sm">
      <div className="flex min-h-9 items-center gap-2 border-b border-border/70 bg-background/55 px-3 py-1">
        <span className="min-w-0 flex-1 truncate text-xs font-medium text-foreground">{title}</span>
        <span className="truncate text-[10.5px] text-muted-foreground">{renderer.plugin.name}</span>
        {action}
      </div>
      <div style={{ height }}>
        {near && (
          <PluginFileView
            renderer={renderer}
            file={file}
            onResize={(next) => {
              const accepted = governor.accept(next);
              if (accepted !== null) setHeight(Math.min(accepted, MAX_HEIGHT));
            }}
          />
        )}
      </div>
    </div>
  );
}
