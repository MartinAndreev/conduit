import { BookOpen, Check, Download, ExternalLink, FolderGit2, Plus, Search, ShieldCheck } from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { useSkillsCatalog } from '@/hooks/useSkillsCatalog';
import { cn } from '@/lib/utils';
import type { RegistrySkillItem } from '@/lib/types';

export interface SkillsCatalogViewProps {
  skills: RegistrySkillItem[];
  onInstallSkill?: (skillId: string) => void;
  onAddRepoSource?: (repoURL: string) => void;
}

export function SkillsCatalogView({ skills, onInstallSkill, onAddRepoSource }: SkillsCatalogViewProps) {
  const { state, dispatch, enriched, filtered, active, installSkill } = useSkillsCatalog(
    skills,
    onInstallSkill,
  );

  return (
    <div className="flex h-full flex-col bg-background text-foreground overflow-hidden">
      <header className="flex h-11 shrink-0 items-center justify-between gap-3 border-b border-border bg-panel/70 px-4">
        <div className="flex items-center gap-2">
          <BookOpen className="h-4 w-4 text-violet-400" />
          <h1 className="text-xs font-semibold">Skills &amp; Repo Registry</h1>
          <Badge variant="secondary" className="font-mono text-[10px]">
            {enriched.filter((s) => s.installed).length} installed
          </Badge>
        </div>
        <div className="flex items-center gap-2">
          <Badge variant="success" className="text-[10px]">
            <ShieldCheck className="h-3 w-3" /> .conduit/ trust gate active
          </Badge>
        </div>
      </header>

      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border/80 bg-panel/35 px-4 py-2">
        <div className="flex items-center gap-1 rounded-md border border-border bg-background/80 p-0.5 text-[11px]">
          {(
            [
              { id: 'all', label: `All (${enriched.length})` },
              { id: 'installed', label: `Installed (${enriched.filter((s) => s.installed).length})` },
              { id: 'registry', label: 'Available from Repo' },
            ] as const
          ).map((item) => (
            <button
              key={item.id}
              type="button"
              onClick={() => dispatch({ type: 'set_tab', tab: item.id })}
              className={cn(
                'rounded px-2.5 py-1 font-medium cursor-pointer transition-colors',
                state.tab === item.id ? 'bg-accent text-foreground' : 'text-muted-foreground hover:text-foreground',
              )}
            >
              {item.label}
            </button>
          ))}
        </div>

        <form
          className="flex items-center gap-1.5 flex-1 max-w-md"
          onSubmit={(e) => {
            e.preventDefault();
            if (state.repoURL.trim()) onAddRepoSource?.(state.repoURL.trim());
          }}
        >
          <div className="relative flex-1">
            <FolderGit2 className="pointer-events-none absolute left-2 top-1.5 h-3.5 w-3.5 text-muted-foreground" />
            <Input
              value={state.repoURL}
              onChange={(e) => dispatch({ type: 'set_repo_url', repoURL: e.target.value })}
              placeholder="Git repo URL with SKILL.md files..."
              className="h-7 pl-7 font-mono text-[11px]"
            />
          </div>
          <Button type="submit" size="sm" variant="secondary">
            <Plus className="h-3 w-3" />
            <span>Sync repo</span>
          </Button>
        </form>

        <div className="relative w-48">
          <Search className="pointer-events-none absolute left-2 top-1.5 h-3.5 w-3.5 text-muted-foreground" />
          <Input
            value={state.search}
            onChange={(e) => dispatch({ type: 'set_search', search: e.target.value })}
            placeholder="Filter skills..."
            className="h-7 pl-7 text-xs"
          />
        </div>
      </div>

      <div className="flex min-h-0 flex-1 overflow-hidden">
        <div className="flex-1 overflow-y-auto p-4 grid grid-cols-1 lg:grid-cols-2 gap-3 content-start">
          {filtered.map((sk) => {
            const selected = active?.id === sk.id;
            return (
              <div
                key={sk.id}
                onClick={() => dispatch({ type: 'select_skill', skillId: sk.id })}
                className={cn(
                  'rounded-xl border bg-card p-3.5 space-y-2.5 cursor-pointer transition-colors',
                  selected ? 'border-primary/50 ring-1 ring-primary/30' : 'border-border hover:border-border/90',
                )}
              >
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <span className="text-xs font-semibold text-foreground">{sk.name}</span>
                      <span className="font-mono text-[11px] text-sky-300">{sk.slashCommand}</span>
                    </div>
                    <div className="font-mono text-[10px] text-muted-foreground truncate mt-0.5">{sk.repoURL}</div>
                  </div>
                  {sk.installed ? (
                    <Badge variant="success" className="shrink-0">
                      <Check className="h-2.5 w-2.5" /> Installed
                    </Badge>
                  ) : (
                    <Button
                      size="sm"
                      variant="default"
                      onClick={(e) => {
                        e.stopPropagation();
                        installSkill(sk.id);
                      }}
                    >
                      <Download className="h-3 w-3" />
                      <span>Install</span>
                    </Button>
                  )}
                </div>

                <p className="text-[11.5px] text-muted-foreground leading-relaxed">{sk.description}</p>

                <div className="flex items-center justify-between gap-2 pt-0.5">
                  <div className="flex flex-wrap gap-1">
                    {sk.tags.map((tg) => (
                      <Badge key={tg} variant="secondary" className="text-[9.5px]">
                        {tg}
                      </Badge>
                    ))}
                  </div>
                  <span className="text-[10px] text-muted-foreground">{sk.author}</span>
                </div>
              </div>
            );
          })}
        </div>

        {active && (
          <aside className="hidden xl:flex w-[360px] shrink-0 flex-col border-l border-border bg-panel/60">
            <div className="flex items-center justify-between border-b border-border px-3.5 py-2">
              <span className="font-mono text-[11px] font-semibold text-foreground">{active.id}/SKILL.md</span>
              <a
                href={`https://${active.repoURL}`}
                target="_blank"
                rel="noreferrer"
                className="inline-flex items-center gap-1 text-[11px] text-violet-300 hover:underline"
              >
                Source <ExternalLink className="h-3 w-3" />
              </a>
            </div>
            <pre className="flex-1 overflow-auto p-3.5 font-mono text-[11px] leading-relaxed whitespace-pre-wrap text-foreground/90">
              {active.body}
            </pre>
          </aside>
        )}
      </div>
    </div>
  );
}
