import type {
  PluginConnectionDTO,
  PluginConnectionsSpecDTO,
  PluginRuntimeSnapshotDTO,
  PluginStagedInstallDTO,
  PluginUpdateCheckDTO,
} from '@/shared/api/types';

const databaseConnections: PluginConnectionsSpecDTO = {
  fields: [
    { id: 'host', label: 'Host', type: 'text', required: true },
    { id: 'port', label: 'Port', type: 'number', default: 5432 },
    {
      id: 'ssl_mode',
      label: 'SSL',
      type: 'select',
      options: [
        { value: 'require', label: 'Always' },
        { value: 'disable', label: 'Never' },
      ],
    },
    { id: 'pooled', label: 'Through a pooler', type: 'boolean' },
    { id: 'password', label: 'Password', type: 'secret', required: true },
    { id: 'client_key', label: 'Client key', type: 'secret' },
  ],
  allow_write_toggle: true,
};

export const sampleConnections: PluginConnectionDTO[] = [
  {
    id: 'c1',
    name: 'Staging',
    fields: { host: 'staging.example.com', port: 5433, ssl_mode: 'require', pooled: true },
    secret_fields: ['password', 'client_key'],
    access: 'write',
    state: 'open',
    created_at: '2026-12-01T10:00:00Z',
    updated_at: '2026-12-01T10:00:00Z',
  },
  {
    id: 'c2',
    name: 'Production',
    fields: { host: 'db.example.com', port: 5432 },
    secret_fields: ['password'],
    access: 'read',
    state: 'failed',
    error: 'password authentication failed',
    created_at: '2026-12-01T10:00:00Z',
    updated_at: '2026-12-01T10:00:00Z',
  },
];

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
    connections: databaseConnections,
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
    backend: {
      transport: 'stdio_jsonrpc',
      command: 'bin/server',
      args: ['--name', 'a b'],
      connections: databaseConnections,
    },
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
      { kind: 'connection_secret', to: 'Client key (client_key)' },
      { kind: 'write_connections', to: 'write' },
      { kind: 'files' },
    ],
  },
};

export const runningDatabasePlugin: PluginRuntimeSnapshotDTO = {
  ...databasePlugin,
  enabled: true,
  trusted: true,
  state: 'running',
  approval: { kind: 'approved', reason: 'unchanged', content_hash: 'sha256:aaa', origin: { kind: 'manual' } },
  writable_connections: ['Staging'],
};

/** An MCP server: its tools are known only while it runs. */
export const mcpServerPlugin: PluginRuntimeSnapshotDTO = {
  ...runningDatabasePlugin,
  id: 'acme.docs',
  name: 'Docs',
  description: 'Search in the documentation',
  writable_connections: undefined,
  access: {
    level: 'trusted-process',
    processes: [{ source: 'backend', command: 'docs-mcp', command_line: 'docs-mcp' }],
    tools_from_server: true,
  },
  agent_tools: [
    {
      name: 'plugin__acme_docs__search',
      plugin_id: 'acme.docs',
      plugin_name: 'Docs',
      tool: 'search',
      access: 'read',
    },
    { name: 'plugin__acme_docs__publish', plugin_id: 'acme.docs', plugin_name: 'Docs', tool: 'publish', access: 'write' },
  ],
  manifest: {
    schema_version: 2,
    id: 'acme.docs',
    name: 'Docs',
    version: '1.1.0',
    execution: 'trusted-process',
    backend: { transport: 'mcp_stdio', command: 'docs-mcp' },
    contributes: {},
  },
};

/** Hears events, sleeps between them, and may start agents. */
export const listeningPlugin: PluginRuntimeSnapshotDTO = {
  ...mcpServerPlugin,
  id: 'acme.messenger',
  name: 'Messenger',
  description: 'Sends you what the agents finished',
  state: 'sleeping',
  access: {
    level: 'trusted-process',
    processes: [{ source: 'backend', command: 'bin/messenger', command_line: 'bin/messenger' }],
    events: ['turn.completed', 'approval.requested'],
    permissions: ['agents.run', 'notifications.create'],
  },
  agent_tools: [],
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

/** The tag of the installed version points to other files now, and one of its tools claims to only read. */
export const movedTagDatabasePlugin: PluginRuntimeSnapshotDTO = {
  ...databasePlugin,
  enabled: true,
  approval: {
    kind: 'required',
    reason: 'tag_moved',
    content_hash: 'sha256:fff',
    origin: { kind: 'git', repository, commit: 'f'.repeat(40), tag: 'v1.1.0' },
    approved_version: '1.1.0',
    changes: [
      { kind: 'tag_moved', from: commit, to: 'f'.repeat(40) },
      { kind: 'tool_now_reads', to: 'execute' },
      { kind: 'files' },
    ],
  },
};

/** A linked folder whose program is a package from the network. */
export const linkedPackagePlugin: PluginRuntimeSnapshotDTO = {
  ...databasePlugin,
  source: 'dev',
  manifest_path: '/home/me/work/database/plugin.json',
  approval: { ...databasePlugin.approval, origin: { kind: 'dev', path: '/home/me/work/database' } },
  access: {
    level: 'trusted-process',
    processes: [{ source: 'backend', command: 'npx', args: ['-y', 'db-mcp'], command_line: 'npx -y db-mcp', downloads_code: true }],
    tools_from_server: true,
  },
};
