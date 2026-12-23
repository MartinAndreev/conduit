import type { Meta, StoryObj } from '@storybook/react';
import { Check, GitBranch, Play, Search, ShieldAlert, Sparkles } from 'lucide-react';
import { Button } from './button';
import { Badge } from './badge';
import { Input, Textarea } from './input';
import { Tabs, TabsContent, TabsList, TabsTrigger } from './tabs';
import { Avatar, Progress, Separator } from './primitives';
import { Switch } from './switch';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from './select';
import { SearchableSelect } from './searchable-select';
import { EffortSlider } from './effort-slider';
import { DataTable, createDataTableColumnHelper } from './data-table';

const meta: Meta = {
  title: 'UI Kit / Primitives',
  tags: ['autodocs'],
};

export default meta;

export const AllPrimitives: StoryObj = {
  render: () => (
    <div className="p-6 max-w-3xl space-y-6 bg-background text-foreground">
      <div>
        <h2 className="text-sm font-semibold mb-1">Conduit shadcn/ui Kit (Orca-inspired Compact Dark)</h2>
        <p className="text-xs text-muted-foreground">
          Calm slate surfaces, hairline borders, compact desktop density, restrained violet accent.
        </p>
      </div>

      <Separator />

      <section className="space-y-2">
        <div className="text-[11px] uppercase tracking-wider text-muted-foreground font-medium">Buttons</div>
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="default">Primary Action</Button>
          <Button variant="secondary">Secondary</Button>
          <Button variant="outline">Outline</Button>
          <Button variant="ghost">Ghost</Button>
          <Button variant="success">
            <Check className="h-3.5 w-3.5" /> Approve
          </Button>
          <Button variant="destructive">
            <ShieldAlert className="h-3.5 w-3.5" /> Dismiss
          </Button>
          <Button size="sm" variant="secondary">
            Small
          </Button>
          <Button size="icon" variant="outline" aria-label="Run">
            <Play className="h-3.5 w-3.5" />
          </Button>
        </div>
      </section>

      <section className="space-y-2">
        <div className="text-[11px] uppercase tracking-wider text-muted-foreground font-medium">Badges</div>
        <div className="flex flex-wrap items-center gap-2">
          <Badge variant="default">
            <Sparkles className="h-3 w-3" /> Claude
          </Badge>
          <Badge variant="secondary">local</Badge>
          <Badge variant="outline">
            <GitBranch className="h-3 w-3" /> feat/con-9
          </Badge>
          <Badge variant="success">CI passing</Badge>
          <Badge variant="warning">2 modified</Badge>
          <Badge variant="destructive">Conflict</Badge>
          <Badge variant="info">PR #28</Badge>
        </div>
      </section>

      <section className="space-y-2">
        <div className="text-[11px] uppercase tracking-wider text-muted-foreground font-medium">Avatars, Switches &amp; Progress</div>
        <div className="flex flex-wrap items-center gap-4">
          <Avatar label="AS" status="online" accent="bg-violet-500/20 text-violet-200" />
          <Avatar label="BE" status="busy" accent="bg-sky-500/20 text-sky-200" />
          <Avatar label="RV" status="idle" accent="bg-emerald-500/20 text-emerald-200" />
          <label className="inline-flex items-center gap-2 text-xs text-muted-foreground">
            <Switch defaultChecked /> Active
          </label>
          <label className="inline-flex items-center gap-2 text-xs text-muted-foreground">
            <Switch /> Muted
          </label>
          <EffortSlider value="high" onChange={() => {}} />
          <div className="w-56 space-y-1">
            <div className="flex justify-between text-[11px] text-muted-foreground">
              <span>Claude quota</span>
              <span className="font-mono">62%</span>
            </div>
            <Progress value={62} />
          </div>
        </div>
      </section>

      <section className="space-y-2">
        <div className="text-[11px] uppercase tracking-wider text-muted-foreground font-medium">
          Inputs, Custom Select &amp; Tabs
        </div>
        <div className="grid grid-cols-3 gap-3">
          <div className="relative">
            <Search className="h-3.5 w-3.5 text-muted-foreground absolute left-2 top-1.5" />
            <Input className="pl-7" placeholder="Search bots, projects..." />
          </div>
          <Select defaultValue="claude">
            <SelectTrigger size="sm" aria-label="Sample agent select">
              <SelectValue placeholder="Choose agent" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="claude">
                <span className="h-2 w-2 rounded-full bg-amber-400" />
                Claude
              </SelectItem>
              <SelectItem value="codex">
                <span className="h-2 w-2 rounded-full bg-emerald-400" />
                Codex
              </SelectItem>
              <SelectItem value="opencode">
                <span className="h-2 w-2 rounded-full bg-sky-400" />
                OpenCode
              </SelectItem>
              <SelectItem value="antigravity">
                <span className="h-2 w-2 rounded-full bg-violet-400" />
                Antigravity
              </SelectItem>
            </SelectContent>
          </Select>
          <SearchableSelect
            value="claude-opus-5-6"
            onValueChange={() => {}}
            ariaLabel="Sample searchable model select"
            className="w-full"
            searchableThreshold={2}
            options={[
              { value: 'claude-opus-5-6', label: 'Opus 5.6 (claude-opus-5-6)' },
              { value: 'claude-sonnet-5-6', label: 'Sonnet 5.6 (claude-sonnet-5-6)' },
              { value: 'gpt-6.3-astra', label: 'GPT-6.3-Astra' },
              { value: 'gemini-neon', label: 'Gemini Neon' },
            ]}
          />
          <Tabs defaultValue="files">
            <TabsList>
              <TabsTrigger value="files">Files</TabsTrigger>
              <TabsTrigger value="changes">Changes</TabsTrigger>
              <TabsTrigger value="notes">Notes</TabsTrigger>
            </TabsList>
            <TabsContent value="files" />
          </Tabs>
        </div>
        <Textarea placeholder="Message @backend or type / for commands..." />
      </section>
    </div>
  ),
};

interface SampleRow {
  key: string;
  title: string;
  provider: string;
  status: 'Done' | 'In Review' | 'In Progress';
}

const sampleHelper = createDataTableColumnHelper<SampleRow>();
const sampleColumns = sampleHelper.columns([
  sampleHelper.accessor('key', {
    header: 'Key',
    cell: (info) => <span className="font-mono text-muted-foreground">{info.getValue()}</span>,
  }),
  sampleHelper.accessor('title', {
    header: 'Title',
    cell: (info) => <span className="font-medium text-foreground">{info.getValue()}</span>,
  }),
  sampleHelper.accessor('provider', {
    header: 'Provider',
    cell: (info) => <Badge variant="secondary">{info.getValue()}</Badge>,
  }),
  sampleHelper.accessor('status', {
    header: 'Status',
    cell: (info) => (
      <Badge variant={info.getValue() === 'Done' ? 'success' : 'info'}>{info.getValue()}</Badge>
    ),
  }),
]);

const sampleRows: SampleRow[] = [
  { key: 'CON-9', title: 'React + shadcn/ui Wails SPA Shell', provider: 'Linear', status: 'In Review' },
  { key: '#28', title: 'CQRS HTTP controllers + validator/v10', provider: 'GitHub', status: 'Done' },
  { key: 'PLAT-412', title: 'TanStack Query + DataTable migration', provider: 'Jira', status: 'In Progress' },
];

export const SortableDataTable: StoryObj = {
  render: () => (
    <div className="p-6 max-w-3xl bg-background text-foreground space-y-3">
      <div>
        <h3 className="text-xs font-semibold">TanStack Table v9 DataTable Primitive</h3>
        <p className="text-[11px] text-muted-foreground">Click column headers to sort ascending/descending.</p>
      </div>
      <div className="rounded-lg border border-border overflow-hidden">
        <DataTable data={sampleRows} columns={sampleColumns} />
      </div>
    </div>
  ),
};
