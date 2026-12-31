// Wire DTOs mirroring Conduit Go daemon JSON responses 1:1.

export type Locale = 'en' | 'bg';

export type RailSection =
  | 'workspace'
  | 'notifications'
  | 'kanban'
  | 'automations'
  | 'artifacts'
  | 'skills'
  | 'remote'
  | 'settings';

/** A tab that a plugin adds. */
export type PluginTabId = `plugin:${string}`;

export type CenterTab = 'chat' | 'editor' | 'notes' | 'memory' | 'browser' | 'terminal' | PluginTabId;

export type InspectorTab = 'files' | 'changes' | 'todo' | 'notes' | 'pr' | PluginTabId;

export interface DaemonBootstrapConfig {
  http_url: string;
  auth_token: string;
  instance_id?: string;
  locale?: Locale;
  mode?: 'wails' | 'daemon' | 'proxy' | 'remote';
  remote_authenticated?: boolean;
  machine_name?: string;
}

/** Whether the desktop window has a daemon that it can work with. */
export interface LocalDaemonDTO {
  state: 'starting' | 'ready' | 'other_version' | 'failed';
  app_version: string;
  daemon_version?: string;
  can_restart: boolean;
  /** Missing when the daemon can't tell. */
  work?: { agents: number; terminals: number };
  problem?: 'no_program' | 'not_started' | 'no_answer' | 'not_stopped';
  detail?: string;
  log_file?: string;
  locale?: Locale;
}

export interface HealthStatus {
  instance_id: string;
  pid: number;
  state: string;
  version?: string;
  head_cursor: number;
  active_pty_count?: number;
  started_at: string;
  uptime_ms: number;
}

export interface StartupStepDTO {
  id: string;
  status: string;
  reason?: string;
}

export interface StartupDiagnosticDTO {
  code: string;
  severity: string;
  step: string;
  harness?: string;
  details: string;
}

export interface StartupObservationDTO {
  harness: string;
  kind: string;
  path?: string;
  version?: string;
  capabilities: {
    session_protocol: string;
    authentication: string;
    models: string;
  };
}

export interface StartupState {
  generation: number;
  active: boolean;
  pending_cleanup: boolean;
  snapshot: {
    operation_id: string;
    revision: number;
    status: string;
    steps?: StartupStepDTO[];
    observations?: StartupObservationDTO[];
    diagnostics?: StartupDiagnosticDTO[];
    config_path?: string;
  };
}

export interface ProjectDTO {
  id: string;
  name: string;
  canonical_path: string;
}

export interface ProjectPMMappingDTO {
  provider: string;
  team?: string;
  project_key?: string;
}

export type AutoApproveRuleKind = 'command' | 'network' | 'filesystem';

export interface AutoApproveRuleDTO {
  id?: string;
  kind: AutoApproveRuleKind;
  pattern: string;
  bot_id?: string;
  label?: string;
}

export interface ProjectSettingsDTO {
  project_id: string;
  display_name?: string;
  default_base_branch?: string;
  setup_command?: string;
  pm_mappings?: ProjectPMMappingDTO[];
  auto_approve_rules?: AutoApproveRuleDTO[];
  updated_at?: string;
}

export interface UpdateProjectSettingsPayload {
  display_name?: string;
  default_base_branch?: string;
  setup_command?: string;
  pm_mappings?: ProjectPMMappingDTO[];
  auto_approve_rules?: AutoApproveRuleDTO[];
}

export interface CatalogEntryDTO {
  project: ProjectDTO;
  directory: {
    kind: string;
    canonical_path?: string;
    name?: string;
    cause?: string;
  };
}

export interface RegisterProjectPayload {
  path: string;
  base_dir?: string;
  name?: string;
  create_if_missing?: boolean;
  init_git?: boolean;
}

export interface RegistrationOutcomeDTO {
  kind: 'allowed' | 'existing' | 'rejected';
  project: ProjectDTO;
  directory: {
    kind: string;
    canonical_path?: string;
    name?: string;
    cause?: string;
  };
  persisted: boolean;
  reason?: string;
}

export interface ThreadDTO {
  id: string;
  project_id: string;
  kind: 'free' | 'task';
  status: 'active' | 'archived';
  title: string;
  slug: string;
  integration_worktree_id?: string;
  base_branch?: string;
  linked_task_kind?: string;
  linked_task_id?: string;
  version: number;
  created_at: string;
  updated_at: string;
}

/** A worktree that archiving did not delete. */
export interface KeptWorktreeDTO {
  worktree_id: string;
  branch: string;
  path: string;
  /** `child_kept`: it stays only because a worktree made from it stays. */
  reason: 'unsaved' | 'child_kept' | 'in_use' | 'failed';
}

export interface ArchivedThreadDTO extends ThreadDTO {
  kept_worktrees?: KeptWorktreeDTO[];
}

export interface WorktreeCacheDTO {
  ID: string;
  ProjectID: string;
  ThreadID: string;
  ParentWorktreeID: string;
  Role: 'integration' | 'child' | 'automation';
  CanonicalPath: string;
  BranchName: string;
  BaseBranch: string;
  HeadCommitSHA: string;
  Dirty: boolean;
  Availability: 'available' | 'missing' | 'conflict' | 'removed';
  Version: number;
  SyncedAt: string;
}

export interface WorktreeMetadataDTO {
  worktree_id: string;
  project_id: string;
  owner_bot_id?: string;
  conflict_files?: string[];
  conflict_message?: string;
  merged_into_sha?: string;
  merged_at?: string;
}

export interface WorktreeViewDTO {
  worktree: WorktreeCacheDTO;
  metadata?: WorktreeMetadataDTO;
}

export interface BotScheduleSettings {
  look_around_enabled: boolean;
  look_around_interval: string;
  memory_upkeep_enabled: boolean;
  memory_upkeep_cadence: string;
  stale_after_days: number;
}

export interface BotNotificationSettings {
  mute_all: boolean;
  needs_permission: boolean;
  task_complete: boolean;
  couldnt_finish: boolean;
}

export interface EffectiveBotProfile {
  id: string;
  handle: string;
  name: string;
  avatar?: string;
  avatar_image?: string;
  description?: string;
  role: string;
  recommended_tier?: string;
  project_scope?: string;
  excluded_projects?: string[];
  access_policy?: 'only_you' | 'all_threads' | 'mentioned_only';
  skills?: string[];
  groups?: string[];
  soul: string;
  primary_source: string;
  is_builtin?: boolean;
  has_user_override?: boolean;
  has_repo_override: boolean;
  enabled: boolean;
  effective_capabilities: string[];
  denied_capabilities?: string[];
  workspace_writable: boolean;
  schedule?: BotScheduleSettings;
  notifications?: BotNotificationSettings;
  mapping?: {
    kind?: string;
    Kind?: string;
    harness?: string;
    model?: string;
    variant?: string;
    speed_mode?: string;
    context_window_tokens?: number;
    reason?: string;
    Target?: {
      HarnessID?: string;
      ProviderID?: string;
      ModelID?: string;
      Variant?: string;
      SpeedMode?: string;
      ContextWindowTokens?: number;
    };
  };
}

export interface UpsertBotPayload {
  new_id?: string;
  name?: string;
  avatar?: string;
  avatar_image?: string;
  description?: string;
  role?: string;
  recommended_tier?: 'fast' | 'balanced' | 'reasoning';
  project_scope?: string;
  excluded_projects?: string[];
  access_policy?: 'only_you' | 'all_threads' | 'mentioned_only';
  workspace_writable?: boolean;
  enabled?: boolean;
  denied_capabilities?: string[];
  skills?: string[];
  groups?: string[];
  schedule?: BotScheduleSettings;
  notifications?: BotNotificationSettings;
  soul?: string;
  harness_id?: string;
  provider_id?: string;
  model_id?: string;
  variant?: string;
  speed_mode?: string;
  context_window_tokens?: number;
}

export interface BotGroupDTO {
  id: string;
  name: string;
  description?: string;
  members: string[];
}

export interface SkillDTO {
  id: string;
  name: string;
  description?: string;
  slash_command?: string;
  roles?: string[];
  tags?: string[];
  body?: string;
  source?: string;
  owner_bot_id?: string;
}

export interface HarnessSpeedModeDTO {
  id: string;
  label: string;
  description?: string;
}

export interface HarnessModelOptionDTO {
  id: string;
  label: string;
  provider_id?: string;
  context_window_tokens?: number;
  effort_levels?: string[];
  default_effort?: string;
  speed_modes?: HarnessSpeedModeDTO[];
}

export interface HarnessPermissionModeDTO {
  id: string;
  label: string;
  writable: boolean;
}

export interface HarnessCatalogItemDTO {
  id: string;
  label: string;
  installed: boolean;
  executable_path?: string;
  supports_read_only: boolean;
  permission_modes: HarnessPermissionModeDTO[];
  effort_levels?: string[];
  models: HarnessModelOptionDTO[];
}

export interface BotMemoryDocument {
  bot_id: string;
  scope: 'global' | 'project';
  project_id?: string;
  content: string;
  content_hash: string;
  version: number;
  updated_at: string;
}

export interface BotMemoryRevision {
  version: number;
  actor: string;
  summary?: string;
  content_hash: string;
  created_at: string;
}

export interface ConversationDTO {
  id: string;
  mode: 'group' | 'thread_dm' | 'global_home';
  project_id?: string;
  thread_id?: string;
  dm_bot_id?: string;
  created_at: string;
  updated_at: string;
}

export interface ModelSelectionDTO {
  harness_id: string;
  provider_id?: string;
  model_id: string;
  variant?: string;
  speed_mode?: string;
  context_window_tokens?: number;
}

export interface ConversationModelViewDTO {
  conversation_id: string;
  mode: 'group' | 'thread_dm' | 'global_home';
  direct_chat: boolean;
  bot_id?: string;
  active: ModelSelectionDTO;
  default: ModelSelectionDTO;
  overridden: boolean;
  updated_at?: string;
  handoff_applied?: boolean;
}

export interface ContextBreakdownItemDTO {
  id?: string;
  name: string;
  tokens: number;
  percent: number;
  deferred?: boolean;
}

export interface BotContextWindowDTO {
  bot_id: string;
  bot_name: string;
  handle: string;
  avatar?: string;
  avatar_image?: string;
  model: ModelSelectionDTO;
  used_tokens: number;
  context_limit_tokens: number;
  usage_percent: number;
  source: 'provider_report' | 'provider_usage' | 'estimated' | string;
  warm_session_active: boolean;
  auto_compact_threshold: number;
  auto_compact_at_tokens?: number;
  breakdown?: ContextBreakdownItemDTO[];
  breakdown_source?: 'provider_report' | 'estimated' | string;
  last_compacted_at?: string;
  updated_at?: string;
}

export interface ConversationContextViewDTO {
  conversation_id: string;
  mode: 'group' | 'thread_dm' | 'global_home';
  max_usage_percent: number;
  total_messages: number;
  uncompacted_messages: number;
  compacted_through_seq: number;
  last_compacted_at?: string;
  auto_compact_enabled: boolean;
  auto_compact_threshold: number;
  bots: BotContextWindowDTO[];
}

export interface CollapsibleEntryDTO {
  kind: string;
  label: string;
  detail?: string;
  status?: string;
  duration_ms?: number;
  collapsed: boolean;
}

export interface AttachmentDTO {
  id: string;
  conversation_id: string;
  message_id?: string;
  file_name: string;
  media_type: string;
  kind: 'image' | 'text' | 'file';
  size_bytes: number;
  created_at: string;
}

export interface ChatMessageDTO {
  id: string;
  conversation_id: string;
  sequence: number;
  author_kind: 'human' | 'bot' | 'system';
  author_id: string;
  content: string;
  mentions?: string[];
  target_bots?: string[];
  slash_command?: string;
  hop_depth?: number;
  collapsible?: CollapsibleEntryDTO[];
  attachments?: AttachmentDTO[];
  created_at: string;
}

export type AddressingMode = 'all' | 'default_bot' | 'explicit_only';

export interface GroupChatDefaultsDTO {
  default_addressing: AddressingMode;
  default_bot_id?: string;
}

export interface ThreadSettingsDTO {
  project_id: string;
  thread_id: string;
  default_addressing: string;
  default_bot_id?: string;
  active_bots?: string[];
  max_bot_hops: number;
  paused: boolean;
  pause_reason?: string;
}

export interface UpdateThreadSettingsPayload {
  default_addressing?: AddressingMode;
  default_bot_id?: string;
  active_bots?: string[];
  replace_active_bots?: boolean;
  max_bot_hops?: number;
  max_concurrent_bots?: number;
}

export const GLOBAL_GROUP_PROJECT_ID = '__global__' as const;

export function isBotEnabledForProject(bot: EffectiveBotProfile, projectId?: string): boolean {
  if (!bot.enabled) return false;
  const pid = (projectId ?? '').trim();
  if (!pid || pid === GLOBAL_GROUP_PROJECT_ID) return true;
  const scope = (bot.project_scope ?? '').trim();
  if (scope && scope !== 'all' && scope !== pid) return false;
  return !(bot.excluded_projects ?? []).includes(pid);
}

export interface SlashCommandItem {
  command: string;
  category: 'skill' | 'builtin' | 'mcp';
  description: string;
}

export interface ApprovalCardDTO {
  id: string;
  project_id: string;
  thread_id?: string;
  conversation_id?: string;
  bot_id: string;
  tool_name: string;
  canonical_args_json: string;
  binding_hash: string;
  summary: string;
  agent_rationale?: string;
  status: 'pending' | 'executing' | 'executed' | 'failed' | 'connector_unavailable' | 'dismissed' | 'expired';
  decided_by?: string;
  dismiss_reason?: string;
  error_message?: string;
  version: number;
  created_at: string;
  expires_at: string;
}

export interface NotificationDTO {
  id: string;
  project_id?: string;
  thread_id?: string;
  kind: string;
  severity: 'info' | 'warning' | 'action_required';
  title: string;
  body: string;
  approval_id?: string;
  read_at?: string;
  dismissed_at?: string;
  created_at: string;
}

export interface TreeEntryDTO {
  name: string;
  path: string;
  kind: 'file' | 'dir';
  size_bytes?: number;
  mod_time?: string;
  has_children?: boolean;
  children?: TreeEntryDTO[];
}

export interface FileTreeResponse {
  root_path: string;
  worktree_id?: string;
  base_path?: string;
  entries: TreeEntryDTO[];
  truncated?: boolean;
}

export interface FileContentDTO {
  path: string;
  name: string;
  language: string;
  preview: 'text' | 'binary' | 'too_large' | 'not_file';
  size_bytes: number;
  line_count: number;
  mod_time: string;
  content_hash?: string;
  content?: string;
  reason?: string;
}

export interface FileIndexResponseDTO {
  root_path: string;
  worktree_id?: string;
  files: string[];
  truncated?: boolean;
}

export interface SearchOptionsDTO {
  case_sensitive?: boolean;
  regex?: boolean;
  whole_word?: boolean;
  include_glob?: string;
  exclude_glob?: string;
  limit?: number;
}

export interface ReplaceResponseDTO {
  files_modified: number;
  replacements: number;
  modified_paths?: string[];
}

export interface ChangeEntryDTO {
  path: string;
  original_path?: string;
  status: 'M' | 'A' | 'D' | 'R' | '?' | 'U';
  staged: boolean;
  unstaged: boolean;
  additions: number;
  deletions: number;
  binary?: boolean;
}

export interface ChangesSummaryDTO {
  worktree_id?: string;
  root_path: string;
  branch?: string;
  head_commit_sha?: string;
  is_git_repo: boolean;
  total_additions: number;
  total_deletions: number;
  changes: ChangeEntryDTO[];
}

export interface DiffLineDTO {
  kind: 'context' | 'add' | 'delete' | 'meta';
  old_line?: number;
  new_line?: number;
  content: string;
}

export interface DiffHunkDTO {
  header: string;
  old_start: number;
  old_count: number;
  new_start: number;
  new_count: number;
  lines: DiffLineDTO[];
}

export interface FileDiffDTO {
  path: string;
  status: string;
  language: string;
  additions: number;
  deletions: number;
  binary?: boolean;
  truncated?: boolean;
  unified: string;
  hunks: DiffHunkDTO[];
}

export interface TodoDTO {
  ID: string;
  ProjectID: string;
  ThreadID: string;
  Ordinal: number;
  Title: string;
  Details: string;
  Status: 'pending' | 'in_progress' | 'blocked' | 'done' | 'cancelled';
  OwnerBotID: string;
  BlockerReason: string;
  Version: number;
  CreatedAt: string;
  UpdatedAt: string;
}

export interface HandoverDTO {
  ID: string;
  Sequence: number;
  AuthorActor: string;
  AuthorID: string;
  BranchName: string;
  CommitSHA: string;
  Summary: string;
  CurrentState: string;
  NextStep: string;
  OpenRisks: string;
  CreatedAt: string;
}

export interface MemorySourceDTO {
  kind: 'spec' | 'file' | 'event' | 'assignment' | string;
  path?: string;
  ref?: string;
  blob_hash?: string;
}

export interface ProjectMemoryItemDTO {
  id: string;
  version_id?: string;
  content_hash?: string;
  category: string;
  status: string;
  trust: string;
  visibility?: string;
  content: string;
  version: number;
  updated_at: string;
  approved: boolean;
  sources?: MemorySourceDTO[];
}

export interface ProposalQueueItemDTO {
  record_id: string;
  version_id: string;
  content_hash: string;
  version: number;
  category: string;
  status: string;
  trust: string;
  visibility: string;
  content: string;
  created_at: string;
  no_source: boolean;
  duplicates?: string[];
  merge_hints?: string[];
  sources?: MemorySourceDTO[];
}

export interface AuditSuggestionDTO {
  review_id: string;
  record_id: string;
  version_id: string;
  content_hash: string;
  record_version: number;
  category: string;
  status: string;
  action: 'archive' | 'delete' | string;
  reason: string;
  reviewer: string;
  reviewed_at: string;
}

export interface MemoryPreviewItemDTO {
  record_id: string;
  version_id: string;
  mandatory: boolean;
  trust: string;
  mode: string;
  tokens: number;
  labels?: string[];
}

export interface MemoryPreviewExclusionDTO {
  record_id: string;
  stage: string;
  kind: string;
  reason: string;
}

export interface MemoryPreviewResultDTO {
  kind: string;
  reason?: string;
  tokens: number;
  memory_budget: number;
  search_status: string;
  rendered_text: string;
  items: MemoryPreviewItemDTO[];
  exclusions: MemoryPreviewExclusionDTO[];
}

export interface NoteDTO {
  ID: string;
  ProjectID: string;
  ThreadID: string;
  Slug: string;
  Title: string;
  Content: string;
  Pinned: boolean;
  Version: number;
  UpdatedAt: string;
}

export interface PullRequestDTO {
  ID: string;
  ProjectID: string;
  ThreadID: string;
  WorktreeID: string;
  Provider: 'github' | 'gitlab';
  ExternalID: string;
  URL: string;
  Title: string;
  HeadBranch: string;
  BaseBranch: string;
  State: 'draft' | 'open' | 'merged' | 'closed';
  CIStatus: 'unknown' | 'pending' | 'passing' | 'failing';
  HasMergeConflicts: boolean;
  UnresolvedReviewCount: number;
  SyncedAt: string;
}

export interface DetectedRemoteDTO {
  plugin_id: string;
  provider_name: 'github' | 'gitlab';
  host: string;
  repo: string;
}

export interface CICheckDTO {
  name: string;
  status: string;
  conclusion?: string;
  details_url?: string;
  log_excerpt?: string;
}

export interface CIStatusDTO {
  repo: string;
  ref: string;
  overall: 'passing' | 'failing' | 'pending' | 'unknown' | string;
  partial?: boolean;
  warning?: string;
  checks?: CICheckDTO[];
}

export interface ReviewCommentDTO {
  id: string;
  discussion_id?: string;
  author: string;
  path?: string;
  line?: number;
  body: string;
  resolved?: boolean;
  created_at: string;
  url?: string;
}

export interface LivePullRequestDTO {
  id: string;
  number: number;
  repo: string;
  title: string;
  body?: string;
  state: 'open' | 'draft' | 'merged' | 'closed' | string;
  draft: boolean;
  head_branch: string;
  head_sha?: string;
  base_branch: string;
  author?: string;
  url?: string;
  mergeable?: boolean | null;
  has_conflicts: boolean;
  ci_state?: string;
  updated_at?: string;
}

export interface PullRequestDetailDTO {
  pr: LivePullRequestDTO;
  ci: CIStatusDTO;
  comments: ReviewCommentDTO[];
  comments_error?: string;
  provider: 'github' | 'gitlab' | string;
  unresolved_review_count: number;
  matches_branch?: boolean;
  cached_id?: string;
  cache_warning?: string;
}

export interface PRMonitorViewDTO {
  project_id: string;
  thread_id?: string;
  worktree_id?: string;
  remote?: DetectedRemoteDTO;
  active_branch?: string;
  base_branch?: string;
  auth_required: boolean;
  warning?: string;
  pull_requests: PullRequestDetailDTO[];
  synced_at: string;
}

export interface CreateOrUpdatePRPayload {
  thread_id?: string;
  worktree_id?: string;
  number?: number;
  title: string;
  body?: string;
  head_branch?: string;
  base_branch?: string;
  draft: boolean;
}

export interface GeneratePRDraftPayload {
  thread_id?: string;
  worktree_id?: string;
  head_branch?: string;
  base_branch?: string;
  current_title?: string;
  current_body?: string;
}

export interface GeneratePRDraftDTO {
  title: string;
  body: string;
  model_id?: string;
}

export interface SuggestNextPromptDTO {
  suggestion: string;
  bot_id?: string;
  model_id?: string;
}

export interface ReplyPRCommentPayload {
  thread_id?: string;
  comment_id?: string;
  body: string;
}

export interface MergeIntentPayload {
  thread_id?: string;
  worktree_id?: string;
  method: 'squash' | 'merge' | 'rebase';
  expected_head_sha?: string;
}

export interface HumanMergeIntentDTO {
  merge_token: string;
  provider: string;
  repo: string;
  number: number;
  head_sha: string;
  method: 'squash' | 'merge' | 'rebase';
  expires_at: string;
}

export interface HumanMergePRPayload {
  thread_id?: string;
  worktree_id?: string;
  method: 'squash' | 'merge' | 'rebase';
  commit_title?: string;
  expected_head_sha?: string;
  merge_token: string;
  confirm_human: true;
}

export interface MergePRResultDTO {
  merged: boolean;
  sha?: string;
  message?: string;
}

export interface VerificationRunDTO {
  ID: string;
  Kind: string;
  Status: 'passed' | 'failed' | 'error' | 'skipped';
  Command: string;
  DurationMS: number;
  Summary: string;
  FinishedAt: string;
}

export interface CrossLinkDTO {
  ID: string;
  FromKind: string;
  FromID: string;
  ToKind: string;
  ToID: string;
  Relation: string;
}

export interface HarnessQuotaWindowDTO {
  id: string;
  label: string;
  window_minutes?: number;
  used_percent?: number;
  resets_at?: string;
  event_count?: number;
  input_tokens?: number;
  output_tokens?: number;
  cache_tokens?: number;
}

export interface HarnessExtraUsageDTO {
  enabled: boolean;
  spent: number;
  spend_limit?: number;
  used_percent?: number;
  currency_code?: string;
}

export interface HarnessQuotaSummaryDTO {
  harness_id: string;
  installed?: boolean;
  event_count: number;
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
  cost_micro_usd: number;
  duration_ms: number;
  hop_count: number;
  error_count: number;
  source?: string;
  plan_type?: string;
  used_percent?: number;
  primary_resets_at?: string;
  credits_balance?: number;
  extra_usage?: HarnessExtraUsageDTO;
  updated_at?: string;
  windows?: HarnessQuotaWindowDTO[];
  /** Why there are no percentages of the subscription. */
  live_problem?: 'signed_out' | 'expired' | 'unavailable';
}

export type SettingsSectionId =
  | 'general'
  | 'plugins'
  | 'agents'
  | 'accounts'
  | 'bots'
  | 'orchestration'
  | 'automations'
  | 'skills_mcp'
  | 'integrations'
  | 'remote'
  | 'terminal'
  | 'language_servers'
  | 'git_review'
  | 'appearance'
  | 'notifications'
  | 'shortcuts'
  | 'privacy'
  | 'storage'
  | 'voice'
  | 'project';

export interface RetentionPolicyDTO {
  enabled: boolean;
  event_journal_days: number;
  sessions_days: number;
  notifications_days: number;
  telemetry_days: number;
  activity_traces_days: number;
  vacuum_after_purge: boolean;
}

export interface TableStorageStatDTO {
  name: string;
  label: string;
  category: string;
  row_count: number;
  size_bytes: number;
  purgeable: boolean;
}

export interface StorageStatsDTO {
  db_path: string;
  db_file_bytes: number;
  wal_file_bytes: number;
  total_bytes: number;
  freelist_bytes: number;
  activity_traces_bytes: number;
  activity_traces_rows: number;
  size_method: string;
  tables: TableStorageStatDTO[];
  measured_at: string;
}

export interface PurgeResultDTO {
  ran_at: string;
  duration_ms: number;
  event_journal_deleted: number;
  sessions_deleted: number;
  dispatch_intents_deleted: number;
  context_manifests_deleted: number;
  notifications_deleted: number;
  approvals_deleted: number;
  telemetry_deleted: number;
  verifications_deleted: number;
  activity_traces_cleared: number;
  total_affected: number;
  vacuum_ran: boolean;
  bytes_before: number;
  bytes_after: number;
  bytes_reclaimed: number;
}

export interface RetentionSnapshotDTO {
  policy: RetentionPolicyDTO;
  defaults: RetentionPolicyDTO;
  stats: StorageStatsDTO;
  last_run?: PurgeResultDTO | null;
  last_error?: string;
}

export interface PurgeResponseDTO {
  result: PurgeResultDTO;
  stats: StorageStatsDTO;
}

export interface TerminalSessionDTO {
  id: string;
  project_id: string;
  thread_id?: string;
  worktree_id?: string;
  name: string;
  cwd: string;
  shell: string;
  cols: number;
  rows: number;
  status: 'running' | 'exited' | 'closing' | 'closed';
  exit_code?: number;
  shared_with_bots: boolean;
  last_actor?: 'human' | 'bot';
  last_bot_id?: string;
  pid?: number;
  created_at: string;
  updated_at: string;
  exited_at?: string;
}

export interface TerminalFrameDTO {
  type: 'snapshot' | 'output' | 'exit';
  terminal_id: string;
  seq?: number;
  data?: string;
  status?: string;
  exit_code?: number;
}

export interface CreateTerminalPayload {
  thread_id?: string;
  worktree_id?: string;
  name?: string;
  cwd?: string;
  shell?: string;
  cols?: number;
  rows?: number;
  shared_with_bots?: boolean;
}

export interface UpdateTerminalPayload {
  name?: string;
  shared_with_bots?: boolean;
}

export interface SearchMatchDTO {
  path: string;
  line: number;
  column: number;
  preview: string;
}

export interface SearchResponseDTO {
  query: string;
  root_path: string;
  matches: SearchMatchDTO[];
  truncated?: boolean;
}

export interface LSPProfileDTO {
  id: string;
  name: string;
  language_ids: string[];
  extensions: string[];
  command: string;
  args?: string[];
  root_markers?: string[];
  source?: string;
  install_hint?: string;
  installed: boolean;
  executable_path?: string;
  running?: boolean;
  filenames?: string[];
  /** Set for a server that a plugin adds. */
  plugin?: { id: string; name: string };
  /** Files that an earlier server takes: an extension, or a whole file name. */
  overlaps?: Array<{ files: string; server_name: string }>;
}

export interface LSPPositionDTO {
  line: number;
  character: number;
}

export interface LSPRangeDTO {
  start: LSPPositionDTO;
  end: LSPPositionDTO;
}

export interface LSPDiagnosticDTO {
  range: LSPRangeDTO;
  severity: number; // 1=Error, 2=Warning, 3=Info, 4=Hint
  code?: string;
  source?: string;
  message: string;
}

export interface LSPCompletionItemDTO {
  label: string;
  kind?: number;
  detail?: string;
  documentation?: string;
  insert_text?: string;
}

export interface LSPLocationDTO {
  uri: string;
  path?: string;
  external?: boolean;
  range: LSPRangeDTO;
}

export interface LSPSyncResultDTO {
  profile_id?: string;
  server_name?: string;
  language_id?: string;
  status: 'ready' | 'no_profile' | 'not_installed' | 'failed';
  install_hint?: string;
  available: boolean;
  reason?: string;
  diagnostics: LSPDiagnosticDTO[];
}

export interface LSPSignatureHelpDTO {
  label: string;
  documentation?: string;
  parameters?: Array<{ label: string; documentation?: string }>;
  active_parameter: number;
}

export interface LSPHoverResultDTO {
  contents: string;
  range?: LSPRangeDTO;
  definition?: LSPLocationDTO | null;
}

export interface LSPTextEditDTO {
  range: LSPRangeDTO;
  new_text: string;
}

export interface LSPFileTextEditsDTO {
  uri?: string;
  path: string;
  edits: LSPTextEditDTO[];
  new_content?: string;
  /** Of the saved file, when the edits were written to disk. */
  content_hash?: string;
}

export interface LSPWorkspaceEditDTO {
  files: LSPFileTextEditsDTO[];
}

export interface LSPFormatResultDTO {
  edits: LSPTextEditDTO[];
  formatted: string;
  changed: boolean;
}

export interface LSPCodeActionDTO {
  title: string;
  kind?: string;
  is_preferred?: boolean;
  edit?: LSPWorkspaceEditDTO | null;
}

export interface LSPDocumentSymbolDTO {
  name: string;
  detail?: string;
  kind: number;
  range: LSPRangeDTO;
  selection_range: LSPRangeDTO;
  container_name?: string;
  children?: LSPDocumentSymbolDTO[];
}

export interface LSPRenameResultDTO {
  files: LSPFileTextEditsDTO[];
  files_modified: number;
  edits_applied: number;
}

export interface HarnessQuotaViewDTO {
  window: string;
  since: string;
  until: string;
  summaries: HarnessQuotaSummaryDTO[];
}

export interface DaemonEnvelope {
  cursor: number;
  instance_id: string;
  event_id: string;
  kind: string;
  occurred_at: string;
  payload_version: number;
  payload: Record<string, unknown>;
}

export type WSConnectionState = 'connecting' | 'connected' | 'reconnecting' | 'disconnected';

export type TaskProvider = 'linear' | 'speckit' | 'jira' | 'clickup' | 'github' | 'local';

export type TaskStatusKind = 'backlog' | 'in_progress' | 'in_review' | 'done';

export interface ExternalTaskItem {
  id: string;
  provider: TaskProvider;
  key: string;
  title: string;
  team: string;
  project?: string;
  labels: string[];
  status: TaskStatusKind;
  statusLabel: string;
  priority: 1 | 2 | 3 | 4;
  assignee: { name: string; initials: string; accent?: string };
  updatedLabel: string;
  url: string;
  linkedThreadId?: string;
  linkedBranch?: string;
}

export interface AutomationDTO {
  id: string;
  name: string;
  prompt: string;
  agent: 'claude' | 'codex' | 'opencode' | 'antigravity';
  openIn: 'chat' | 'terminal';
  host: string;
  target: string;
  workspaceMode: 'worktree' | 'new_run';
  sessionMode: 'fresh' | 'reuse';
  scheduleLabel: string;
  timeLabel: string;
  graceLabel: string;
  enabled: boolean;
  lastRunStatus?: 'passed' | 'running' | 'failed';
  lastRunAt?: string;
}

export interface AutomationRunDTO {
  id: string;
  automationId: string;
  automationName: string;
  agent: string;
  status: 'passed' | 'running' | 'failed';
  durationLabel: string;
  startedAt: string;
  summary: string;
}

export interface ArtifactDTO {
  id: string;
  title: string;
  fileName: string;
  kind: 'markdown' | 'html' | 'report' | 'image';
  author: string;
  projectName: string;
  threadTitle?: string;
  sizeLabel: string;
  updatedAt: string;
  shared: boolean;
  content: string;
}

export interface RegistrySkillItem {
  id: string;
  name: string;
  slashCommand: string;
  description: string;
  repoURL: string;
  author: string;
  tags: string[];
  installed: boolean;
  body: string;
}

export interface BrowserTabDTO {
  id: string;
  project_id: string;
  thread_id?: string;
  profile_key: string;
  title: string;
  url: string;
  status: 'starting' | 'ready' | 'closed' | 'error';
  loading: boolean;
  can_go_back: boolean;
  can_go_forward: boolean;
  viewport_width: number;
  viewport_height: number;
  shared_with_bots: boolean;
  created_at: string;
  updated_at: string;
}

export interface BrowserConsoleEntryDTO {
  seq: number;
  level: string;
  text: string;
  source?: string;
  url?: string;
  line_number?: number;
  redaction_count?: number;
  timestamp: string;
}

export interface BrowserNetworkEntryDTO {
  seq: number;
  request_id: string;
  method: string;
  url: string;
  resource_type?: string;
  status?: number;
  status_text?: string;
  mime_type?: string;
  failed?: boolean;
  error_text?: string;
  duration_ms?: number;
  headers?: Record<string, string>;
  redaction_count?: number;
  timestamp: string;
}

export interface BrowserLogsSnapshotDTO {
  tab_id: string;
  url: string;
  console: BrowserConsoleEntryDTO[];
  network: BrowserNetworkEntryDTO[];
  total_redactions: number;
}

export interface BrowserScreenshotDTO {
  tab_id: string;
  url: string;
  title: string;
  mime_type: string;
  data_base64: string;
  viewport_width: number;
  viewport_height: number;
  captured_at: string;
}

export interface BrowserFrameDTO {
  type: 'frame' | 'closed';
  tab_id: string;
  seq?: number;
  mime_type?: string;
  data?: string;
  width?: number;
  height?: number;
}

export interface BrowserInputEventDTO {
  kind: 'mouse_move' | 'mouse_down' | 'mouse_up' | 'wheel' | 'key_down' | 'key_up' | 'text';
  x?: number;
  y?: number;
  button?: 'left' | 'middle' | 'right';
  click_count?: number;
  delta_x?: number;
  delta_y?: number;
  key?: string;
  code?: string;
  text?: string;
  modifiers?: number;
}

export interface BrowserHitTestDTO {
  tag_name?: string;
  selector?: string;
  link_url?: string;
  selection_text?: string;
  is_editable?: boolean;
}

export interface BrowserElementRectDTO {
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface BrowserElementInspectionDTO {
  url: string;
  title?: string;
  tag_name: string;
  selector: string;
  dom_path: string;
  html_snippet: string;
  computed_styles?: Record<string, string>;
  rect: BrowserElementRectDTO;
  pin_x: number;
  pin_y: number;
  viewport_width: number;
  viewport_height: number;
  redaction_count?: number;
}

export interface BrowserContextChatPayload {
  content: string;
  screenshotBase64?: string;
  fileName?: string;
}

export type PluginTransportKind = 'stdio_jsonrpc' | 'mcp_stdio' | 'builtin';
export type PluginCapability = 'pm' | 'git_host';
export type PluginExecutionLevel = 'data' | 'declarative' | 'sandboxed-ui' | 'trusted-process';
export type PluginPermission =
  | 'files.read'
  | 'clipboard.write'
  | 'chat.compose'
  | 'notifications.create'
  | 'threads.read'
  | 'messages.read'
  | 'messages.send'
  | 'cards.read'
  | 'cards.write'
  | 'agents.run';
export type PluginAccessMode = 'read' | 'write';
export type PluginLifecycleState =
  | 'discovered'
  | 'ready'
  | 'starting'
  | 'running'
  /** Starts by itself when there is work for it. */
  | 'sleeping'
  | 'degraded'
  | 'crashed'
  | 'stopped'
  | 'disabled';

export interface PluginMethodDTO {
  name: string;
  access: PluginAccessMode;
  timeout_ms?: number;
}

export interface PluginLanguageDTO {
  id: string;
  name: string;
  extensions?: string[];
  filenames?: string[];
  grammar: string;
  scope_name: string;
  comments?: { line?: string; block?: string[] };
  brackets?: string[][];
}

export interface PluginLanguageServerDTO {
  language_id: string;
  command: string;
  args?: string[];
  extensions?: string[];
  filenames?: string[];
  install_hint?: string;
}

export interface PluginPanelDTO {
  id: string;
  title: string;
  icon?: string;
  location: 'center' | 'right';
  kind: 'components' | 'html';
  entry: string;
}

export interface PluginRendererDTO {
  id: string;
  title: string;
  kind: string;
  extensions?: string[];
  binary?: boolean;
  entry: string;
}

export interface PluginToolDTO {
  name: string;
  description?: string;
  input_schema?: Record<string, unknown>;
  access: PluginAccessMode;
  method: string;
}

export interface PluginContributionsDTO {
  languages?: PluginLanguageDTO[];
  language_servers?: PluginLanguageServerDTO[];
  panels?: PluginPanelDTO[];
  renderers?: PluginRendererDTO[];
  tools?: PluginToolDTO[];
}

/** One setting that the user fills in for each connection of a plugin. */
export interface PluginConnectionFieldDTO {
  id: string;
  label: string;
  type: 'text' | 'number' | 'boolean' | 'select' | 'secret';
  required?: boolean;
  options?: Array<{ value: string; label: string }>;
  default?: string | number | boolean;
  hint?: string;
  /** The field applies only to this choice of a select field. */
  show_when?: { field: string } & ({ value: string; values?: never } | { values: string[]; value?: never });
}

export interface PluginConnectionsSpecDTO {
  fields: PluginConnectionFieldDTO[];
  allow_write_toggle?: boolean;
}

/** Secrets never leave the daemon: `secret_fields` only names the ones that are saved. */
export interface PluginConnectionDTO {
  id: string;
  name: string;
  fields?: Record<string, string | number | boolean>;
  secret_fields?: string[];
  access: PluginAccessMode;
  state: 'closed' | 'opening' | 'open' | 'failed';
  error?: string;
  created_at: string;
  updated_at: string;
}

export interface PluginConnectionInputDTO {
  name: string;
  fields: Record<string, string | number | boolean>;
  /** Only new values. A secret that is left out keeps its value, an empty one is removed. */
  secrets: Record<string, string>;
}

/** Always schema version 2: the daemon converts older manifests. */
export interface PluginManifestDTO {
  schema_version: number;
  id: string;
  name: string;
  version: string;
  description?: string;
  author?: string;
  homepage?: string;
  min_conduit_version?: string;
  execution: PluginExecutionLevel;
  permissions?: PluginPermission[];
  events?: string[];
  builtin?: boolean;
  backend?: {
    transport: PluginTransportKind;
    start?: 'always' | 'on_demand';
    command?: string;
    args?: string[];
    capabilities?: PluginCapability[];
    credential_provider?: string;
    credential_env_var?: string;
    env_passthrough?: string[];
    health_timeout_ms?: number;
    max_restarts?: number;
    methods?: PluginMethodDTO[];
    connections?: PluginConnectionsSpecDTO;
  };
  contributes: PluginContributionsDTO;
}

export type PluginApprovalReason =
  | 'builtin'
  | 'data_only'
  | 'unchanged'
  | 'same_repository'
  | 'development_folder'
  | 'never_approved'
  | 'legacy_trust'
  | 'revoked'
  | 'content_unknown'
  | 'origin_changed'
  | 'repository_changed'
  | 'unnamed_commit'
  | 'tag_moved'
  | 'level_raised'
  | 'permissions_added'
  | 'write_now_reads'
  | 'content_changed';

export type PluginApprovalChangeKind =
  | 'version'
  | 'origin'
  | 'level'
  | 'permission'
  | 'process'
  | 'write_tool'
  | 'write_method'
  | 'connection_secret'
  | 'write_connections'
  | 'tag_moved'
  | 'tool_now_reads'
  | 'method_now_reads'
  | 'credential'
  | 'environment'
  | 'event'
  | 'files';

/** A right that was added has only `to`, one that was removed has only `from`. What now only reads has only `to`. */
export interface PluginApprovalChangeDTO {
  kind: PluginApprovalChangeKind;
  from?: string;
  to?: string;
}

export interface PluginApprovalDTO {
  kind: 'not_required' | 'approved' | 'required';
  reason: PluginApprovalReason;
  changes?: PluginApprovalChangeDTO[];
  /** Identifies the files behind `access`. The trust call has to send it back. */
  content_hash?: string;
  /** `tag` or `branch` is the name that led to `commit`. */
  origin: { kind: 'manual' | 'git' | 'dev'; repository?: string; path?: string; commit?: string; tag?: string; branch?: string };
  approved_version?: string;
  approved_at?: string;
}

export interface PluginProcessDTO {
  source: 'backend' | 'language_server';
  command: string;
  args?: string[];
  command_line: string;
  language_id?: string;
  /** The program can fetch what it runs at every start. */
  downloads_code?: boolean;
}

/** What the plugin wants, in the words of the approval dialog. */
export interface PluginAccessDTO {
  level: PluginExecutionLevel;
  processes?: PluginProcessDTO[];
  permissions?: PluginPermission[];
  /** What its process hears. */
  events?: string[];
  credentials?: Array<{ provider: string; env_var: string }>;
  environment?: string[];
  tools?: Array<{ name: string; description?: string; access: PluginAccessMode; method: string }>;
  /** An MCP server names its tools only after it starts. */
  tools_from_server?: boolean;
  methods?: PluginMethodDTO[];
  connections?: PluginConnectionsSpecDTO;
  panels?: PluginPanelDTO[];
  renderers?: PluginRendererDTO[];
  languages?: PluginLanguageDTO[];
}

export interface PluginAgentToolDTO {
  /** The name that agents see. `tool` is the name inside the plugin. */
  name: string;
  plugin_id: string;
  plugin_name: string;
  tool: string;
  description?: string;
  access: PluginAccessMode;
}

export interface PluginRuntimeSnapshotDTO {
  id: string;
  name: string;
  version: string;
  description?: string;
  author?: string;
  source: 'builtin' | 'user_dir' | 'workspace' | 'dev';
  manifest_path?: string;
  builtin: boolean;
  enabled: boolean;
  /** True when the plugin may run now. `approval` says why. */
  trusted: boolean;
  state: PluginLifecycleState;
  approval: PluginApprovalDTO;
  access: PluginAccessDTO;
  pid?: number;
  restart_count: number;
  max_restarts: number;
  last_exit_code?: number;
  last_error?: string;
  last_health_ms?: number;
  last_healthy_at?: string;
  started_at?: string;
  stderr_tail?: string[];
  /** The tools that agents have from the plugin right now. */
  agent_tools?: PluginAgentToolDTO[];
  /** The names of the connections that can change data. */
  writable_connections?: string[];
  /** The user does not let it start agents. */
  agent_starts_stopped?: boolean;
  manifest: PluginManifestDTO;
  /** Asks for new rights. This version keeps working until a person allows it. */
  waiting_update?: PluginInstallPreviewDTO;
  /** Set for a linked folder. */
  development?: PluginDevelopmentDTO;
}

export interface PluginInstallPreviewDTO {
  manifest: PluginManifestDTO;
  content_hash: string;
  approval: PluginApprovalDTO;
  access: PluginAccessDTO;
}

/** A fetched plugin that is not installed yet. */
export interface PluginStagedInstallDTO {
  install_id: string;
  preview: PluginInstallPreviewDTO;
  expires_at: string;
}

export interface PluginReleaseDTO {
  commit: string;
  tag?: string;
  branch?: string;
}

export interface PluginUpdateCheckDTO {
  plugin_id: string;
  state: 'up_to_date' | 'available' | 'waiting' | 'failed';
  current: PluginReleaseDTO;
  latest?: PluginReleaseDTO;
  /** The installed tag points to another commit now. */
  tag_moved?: boolean;
  code?: string;
  detail?: string;
}

export interface PluginUpdateResultDTO {
  state: 'up_to_date' | 'updated' | 'waiting';
  plugin: PluginRuntimeSnapshotDTO;
}

/** Without `line` the mistake has no place in the file. */
export interface PluginBuildProblemDTO {
  file: string;
  line?: number;
  column?: number;
  message: string;
}

export interface PluginDevelopmentDTO {
  path: string;
  problems?: PluginBuildProblemDTO[];
  reloaded_at?: string;
}

export interface PluginLogsDTO {
  plugin_id: string;
  state?: PluginLifecycleState;
  approval?: PluginApprovalDTO['kind'];
  last_error?: string;
  output: string[];
  development?: PluginDevelopmentDTO;
}

export interface PluginsListResponseDTO {
  plugins: PluginRuntimeSnapshotDTO[];
  warnings?: string[];
}

export type CredentialSource = 'none' | 'os_keychain' | 'oauth' | 'cli_session';

export type OAuthFlowKind = '' | 'mcp_dcr_pkce' | 'pkce' | 'device_flow';

export interface CredentialDescriptorDTO {
  provider: string;
  label: string;
  description: string;
  backend: string;
  source: CredentialSource;
  configured: boolean;
  account?: string;
  masked_hint?: string;
  cli_tool?: string;
  cli_reusable: boolean;
  cli_account?: string;
  oauth_supported?: boolean;
  oauth_flow?: OAuthFlowKind;
  oauth_requires_client_id?: boolean;
  oauth_resource_url?: string;
  oauth_expires_at?: string;
  oauth_has_refresh?: boolean;
  oauth_scope?: string;
  site_url?: string;
  error?: string;
  updated_at?: string;
}

export interface CredentialsListResponseDTO {
  backend: string;
  credentials: CredentialDescriptorDTO[];
}

export type OAuthFlowStatus = 'pending' | 'completed' | 'failed' | 'cancelled';

export interface OAuthSessionViewDTO {
  flow_id: string;
  provider: string;
  flow_kind: OAuthFlowKind;
  status: OAuthFlowStatus;
  authorization_url?: string;
  verification_uri?: string;
  user_code?: string;
  expires_at?: string;
  error?: string;
  descriptor?: CredentialDescriptorDTO;
}

export interface ResourceCategoryDTO {
  id: 'conduit' | 'agents' | 'terminals' | 'browser' | 'plugins' | string;
  label: string;
  rss_bytes: number;
  cpu_percent: number;
  process_count: number;
}

export interface ResourceNodeDTO {
  id: string;
  kind: 'group' | 'daemon' | 'gui' | 'project' | 'thread' | 'agent' | 'terminal' | 'browser' | 'plugin' | string;
  label: string;
  subtitle?: string;
  status?: string;
  pid?: number;
  cpu_percent: number;
  rss_bytes: number;
  process_count?: number;
  project_id?: string;
  thread_id?: string;
  worktree_id?: string;
  bot_id?: string;
  conversation_id?: string;
  terminal_id?: string;
  can_stop?: boolean;
  children?: ResourceNodeDTO[];
}

export interface PTYResourceDTO {
  id: string;
  name: string;
  project_id: string;
  project_name?: string;
  thread_id?: string;
  thread_title?: string;
  worktree_id?: string;
  shell: string;
  cwd: string;
  status: string;
  owner_actor: string;
  last_bot_id?: string;
  shared_with_bots: boolean;
  pid: number;
  cpu_percent: number;
  rss_bytes: number;
  process_count: number;
  created_at: string;
}

export interface ProjectCleanupSummaryDTO {
  project_id: string;
  project_name: string;
  total_worktrees: number;
  stale_worktrees: number;
  archived_threads: number;
}

export interface CleanupSummaryDTO {
  total_worktrees: number;
  stale_worktrees: number;
  archived_threads: number;
  projects: ProjectCleanupSummaryDTO[];
}

export interface ResourceSnapshotDTO {
  collected_at: string;
  system_total_bytes: number;
  total_rss_bytes: number;
  total_cpu_percent: number;
  active_pty_count: number;
  categories: ResourceCategoryDTO[];
  tree: ResourceNodeDTO[];
  ptys: PTYResourceDTO[];
  cleanup: CleanupSummaryDTO;
}

export interface CleanupCandidateDTO {
  project_id: string;
  project_name: string;
  thread_id?: string;
  thread_title?: string;
  thread_archived: boolean;
  worktree_id: string;
  branch_name: string;
  canonical_path: string;
  role: string;
  dirty: boolean;
  missing: boolean;
  size_bytes: number;
  size_approximate?: boolean;
  updated_at: string;
  age_days: number;
  recommended: boolean;
  reason: string;
  active_pty_count: number;
}

export interface CleanupTargetDTO {
  project_id: string;
  worktree_id: string;
}

export interface StartCleanupPayload {
  items: CleanupTargetDTO[];
  delete_branches: boolean;
  force_dirty: boolean;
}

export interface CleanupJobItemDTO {
  project_id: string;
  project_name?: string;
  worktree_id: string;
  branch_name?: string;
  canonical_path?: string;
  role?: string;
  status: 'pending' | 'deleting' | 'deleted' | 'failed';
  error?: string;
}

export interface CleanupJobDTO {
  id: string;
  status: 'running' | 'completed' | 'completed_with_errors';
  total: number;
  completed: number;
  deleted: number;
  failed: number;
  delete_branches: boolean;
  force_dirty: boolean;
  started_at: string;
  finished_at?: string;
  items: CleanupJobItemDTO[];
}

export type AwakeMode = 'off' | 'agent' | 'on';

export interface AwakeStatusDTO {
  mode: AwakeMode;
  keep_screen_on: boolean;
  active: boolean;
  active_work_count: number;
  status_label: string;
  backend: string;
  supported: boolean;
  error?: string;
  updated_at: string;
}

export interface UpdateAwakePayload {
  mode?: AwakeMode;
  keep_screen_on?: boolean;
}

export type UpdatePhase = 'idle' | 'downloading' | 'verifying' | 'ready' | 'restarting' | 'failed';

export interface UpdateProgressDTO {
  phase: UpdatePhase;
  downloaded: number;
  total: number;
  /** A code. The text is under `updates.problem.` in the translations. */
  problem?: string;
  detail?: string;
}

export interface UpdateOfferDTO {
  version: string;
  /** Markdown from the release page. Not trusted. */
  notes: string;
  page_url: string;
  published_at: string;
  size: number;
  /** Why Conduit can't install it by itself: a code under `updates.manual.`. */
  manual_reason?: string;
}

export interface UpdateStatusDTO {
  current_version: string;
  development: boolean;
  automatic: boolean;
  checking: boolean;
  checked_at?: string;
  check_problem?: string;
  offer?: UpdateOfferDTO;
  progress: UpdateProgressDTO;
  running_turns: number;
  open_terminals: number;
  /** The last version whose news the user saw. Empty means none yet. */
  seen_news: string;
}
