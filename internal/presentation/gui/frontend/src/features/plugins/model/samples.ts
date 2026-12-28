import type { PluginRuntimeSnapshotDTO, PluginStagedInstallDTO, PluginUpdateCheckDTO } from '@/shared/api/types';

/** Example plugins for the stories and the tests. */
export const databasePlugin: PluginRuntimeSnapshotDTO = {
  id: 'acme.database',
  name: 'Database',
  version: '1.1.0',
  description: 'Browse and query PostgreSQL',
  source: 'user_dir',
  manifest_path: '/home/me/.conduit/plugins/database/plugin.json',
  builtin: false,
  enabled: false,
  trusted: false,
  state: 'disabled',
  approval: {
    kind: 'required',
    reason: 'never_approved',
    content_hash: 'sha256:aaa',
    origin: { kind: 'manual' },
  },
  access: {
    level: 'trusted-process',
    processes: [
      { source: 'backend', command: 'bin/server', args: ['--name', 'a b'], command_line: 'bin/server --name "a b"' },
      { source: 'language_server', command: 'sqls', command_line: 'sqls', language_id: 'sql' },
    ],
    permissions: ['files.read'],
    credentials: [{ provider: 'postgres', env_var: 'DATABASE_PASSWORD' }],
    environment: ['PGHOST'],
    tools: [{ name: 'execute', description: 'Runs a statement', access: 'write', method: 'db.execute' }],
    methods: [
      { name: 'db.query', access: 'read' },
      { name: 'db.execute', access: 'write' },
    ],
    panels: [{ id: 'main', title: 'Tables', location: 'center', kind: 'components', entry: 'panel.tsx' }],
  },
  restart_count: 0,
  max_restarts: 3,
  manifest: {
    schema_version: 2,
    id: 'acme.database',
    name: 'Database',
    version: '1.1.0',
    execution: 'trusted-process',
    permissions: ['files.read'],
    backend: { transport: 'stdio_jsonrpc', command: 'bin/server', args: ['--name', 'a b'] },
    contributes: {
      panels: [{ id: 'main', title: 'Tables', location: 'center', kind: 'components', entry: 'panel.tsx' }],
      language_servers: [{ language_id: 'sql', command: 'sqls' }],
      tools: [{ name: 'execute', access: 'write', method: 'db.execute' }],
    },
  },
};

export const changedDatabasePlugin: PluginRuntimeSnapshotDTO = {
  ...databasePlugin,
  enabled: true,
  state: 'stopped',
  approval: {
    kind: 'required',
    reason: 'permissions_added',
    content_hash: 'sha256:bbb',
    origin: { kind: 'git', repository: 'https://example.com/database' },
    approved_version: '1.0.0',
    changes: [
      { kind: 'version', from: '1.0.0', to: '1.1.0' },
      { kind: 'permission', to: 'files.read' },
      { kind: 'process', to: 'sqls' },
      { kind: 'environment', from: 'PGPORT' },
      { kind: 'files' },
    ],
  },
};

export const samplePlugins: PluginRuntimeSnapshotDTO[] = [
  {
    id: 'conduit.github',
    name: 'GitHub',
    version: '1.0.0',
    description: 'Pull requests, CI checks, review comments & human-only merge',
    source: 'builtin',
    builtin: true,
    enabled: true,
    trusted: true,
    state: 'ready',
    approval: { kind: 'not_required', reason: 'builtin', origin: { kind: 'manual' } },
    access: { level: 'trusted-process', credentials: [{ provider: 'github', env_var: 'GITHUB_TOKEN' }] },
    restart_count: 0,
    max_restarts: 3,
    manifest: {
      schema_version: 2,
      id: 'conduit.github',
      name: 'GitHub',
      version: '1.0.0',
      execution: 'trusted-process',
      backend: { transport: 'builtin', capabilities: ['git_host'], credential_provider: 'github' },
      contributes: {},
    },
  },
  {
    id: 'custom.tracker',
    name: 'Team tracker',
    version: '0.4.2',
    description: 'Issues of the team',
    source: 'user_dir',
    builtin: false,
    enabled: true,
    trusted: true,
    state: 'crashed',
    restart_count: 2,
    max_restarts: 3,
    last_exit_code: 137,
    last_error: 'plugin exited unexpectedly (code=137): upstream rate limit [REDACTED]',
    stderr_tail: ['[warn] retrying request with token [REDACTED]', 'panic: killed'],
    approval: { kind: 'approved', reason: 'unchanged', content_hash: 'sha256:ccc', origin: { kind: 'manual' }, approved_version: '0.4.2' },
    access: {
      level: 'trusted-process',
      processes: [{ source: 'backend', command: 'tracker', command_line: 'tracker' }],
      credentials: [{ provider: 'tracker', env_var: 'CONDUIT_PLUGIN_TOKEN' }],
    },
    manifest: {
      schema_version: 2,
      id: 'custom.tracker',
      name: 'Team tracker',
      version: '0.4.2',
      execution: 'trusted-process',
      backend: { transport: 'stdio_jsonrpc', command: 'tracker', capabilities: ['pm'], credential_provider: 'tracker' },
      contributes: {},
    },
  },
  databasePlugin,
];

const commit = '1a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d';
const repository = 'https://example.com/database.git';

export const stagedDatabase: PluginStagedInstallDTO = {
  install_id: 'install_1',
  expires_at: '2026-01-01T12:00:00Z',
  preview: {
    manifest: databasePlugin.manifest,
    content_hash: 'sha256:aaa',
    approval: { ...databasePlugin.approval, origin: { kind: 'git', repository, commit, tag: 'v1.1.0' } },
    access: databasePlugin.access,
  },
};

export const stagedGrammar: PluginStagedInstallDTO = {
  ...stagedDatabase,
  preview: {
    manifest: { schema_version: 2, id: 'acme.zig', name: 'Zig', version: '0.1.0', execution: 'data', contributes: {} },
    content_hash: 'sha256:ddd',
    approval: { kind: 'not_required', reason: 'data_only', content_hash: 'sha256:ddd', origin: { kind: 'git', repository, commit, branch: 'main' } },
    access: { level: 'data', languages: [{ id: 'zig', name: 'Zig', grammar: 'zig.json', scope_name: 'source.zig' }] },
  },
};

export const gitDatabasePlugin: PluginRuntimeSnapshotDTO = {
  ...databasePlugin,
  enabled: true,
  trusted: true,
  state: 'running',
  approval: { ...stagedDatabase.preview.approval, kind: 'approved', reason: 'unchanged', approved_version: '1.1.0' },
};

export const databaseUpdateCheck: PluginUpdateCheckDTO = {
  plugin_id: databasePlugin.id,
  state: 'available',
  current: { commit, tag: 'v1.1.0' },
  latest: { commit: 'f'.repeat(40), tag: 'v1.2.0' },
};

/** An update that asks for new rights, while the old version works. */
export const waitingDatabasePlugin: PluginRuntimeSnapshotDTO = {
  ...gitDatabasePlugin,
  waiting_update: {
    manifest: { ...databasePlugin.manifest, version: '1.2.0', permissions: ['files.read', 'chat.compose'] },
    content_hash: 'sha256:eee',
    approval: {
      kind: 'required',
      reason: 'permissions_added',
      content_hash: 'sha256:eee',
      origin: { kind: 'git', repository, commit: 'f'.repeat(40), tag: 'v1.2.0' },
      approved_version: '1.1.0',
      changes: [
        { kind: 'version', from: '1.1.0', to: '1.2.0' },
        { kind: 'permission', to: 'chat.compose' },
      ],
    },
    access: { ...databasePlugin.access, permissions: ['files.read', 'chat.compose'] },
  },
};

export const linkedDatabasePlugin: PluginRuntimeSnapshotDTO = {
  ...gitDatabasePlugin,
  source: 'dev',
  manifest_path: '/home/me/work/database/plugin.json',
  approval: { kind: 'approved', reason: 'development_folder', content_hash: 'sha256:aaa', origin: { kind: 'dev', path: '/home/me/work/database' } },
  stderr_tail: ['listening'],
  development: {
    path: '/home/me/work/database',
    reloaded_at: '2026-01-01T12:00:00Z',
    problems: [
      { file: 'panel.tsx', line: 12, column: 5, message: 'Expected ">" but found "{"' },
      { file: 'plugin.json', message: 'the panel "main" has no title' },
    ],
  },
};
