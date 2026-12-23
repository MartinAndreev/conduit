import { Globe, MonitorPlay, Terminal } from 'lucide-react';
import { Badge } from '@/components/ui/badge';

export function TerminalPlaceholder({ branch, rootPath }: { branch?: string; rootPath?: string }) {
  return (
    <div className="flex h-full flex-col bg-[#0c0f14] text-foreground">
      <div className="flex items-center justify-between border-b border-border/80 bg-panel/60 px-3 py-1.5 text-[11px]">
        <div className="flex items-center gap-2 font-mono">
          <Terminal className="h-3.5 w-3.5 text-emerald-400" />
          <span>zsh · {branch || 'worktree'}</span>
          <Badge variant="secondary">CON-10 PTY + xterm.js</Badge>
        </div>
        <span className="font-mono text-[10px] text-muted-foreground truncate max-w-[280px]">{rootPath}</span>
      </div>
      <div className="flex-1 p-4 font-mono text-xs text-muted-foreground space-y-2">
        <div className="text-emerald-400/90">$ pwd</div>
        <div className="text-foreground/85">{rootPath || '~/Projects/conduit-go'}</div>
        <div className="text-muted-foreground/80 pt-3">
          Shared multi-tab per-worktree PTY terminal (`xterm.js` + Go daemon PTY) is scheduled in milestone CON-10.
        </div>
      </div>
    </div>
  );
}

export function BrowserPlaceholder() {
  return (
    <div className="flex h-full flex-col items-center justify-center bg-background p-8 text-center space-y-2.5">
      <div className="flex h-10 w-10 items-center justify-center rounded-lg border border-border bg-card text-sky-400">
        <MonitorPlay className="h-5 w-5" />
      </div>
      <div className="text-xs font-semibold text-foreground">Embedded Playwright Browser & Annotations</div>
      <p className="max-w-sm text-[11.5px] text-muted-foreground">
        Visual DOM inspection, screenshots, and element annotations land in spec 019 — ready to pair in Split View next to Group Chat.
      </p>
      <Badge variant="outline">Spec 019</Badge>
    </div>
  );
}

export function RailSectionPlaceholder({
  section,
}: {
  section: 'remote';
}) {
  const cfg = {
    remote: {
      icon: Globe,
      title: 'Tailscale & Remote Mobile PWA',
      desc: 'Serve this exact React SPA securely over Tailscale with remote daemon pairing.',
      badge: 'Phase 2',
    },
  }[section];
  const Icon = cfg.icon;
  return (
    <div className="flex h-full flex-col items-center justify-center bg-background p-8 text-center space-y-3">
      <div className="flex h-11 w-11 items-center justify-center rounded-xl border border-border bg-card text-violet-400">
        <Icon className="h-5 w-5" />
      </div>
      <div className="space-y-1">
        <h2 className="text-sm font-semibold text-foreground">{cfg.title}</h2>
        <p className="max-w-md text-xs text-muted-foreground">{cfg.desc}</p>
      </div>
      <Badge variant="default">{cfg.badge}</Badge>
    </div>
  );
}
