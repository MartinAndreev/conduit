import { DaemonAPIError } from '@/shared/api/http';
import type {
  Locale,
  PluginInstallPreviewDTO,
  PluginReleaseDTO,
  PluginRuntimeSnapshotDTO,
  PluginStagedInstallDTO,
  PluginUpdateCheckDTO,
} from '@/shared/api/types';
import { t } from '@/shared/lib/i18n';

/** What the approval dialog shows. The files may not be in place yet. */
export type ReviewedPlugin = Pick<
  PluginRuntimeSnapshotDTO,
  'id' | 'name' | 'version' | 'enabled' | 'manifest_path' | 'approval' | 'access'
>;

export interface PluginProblem {
  text: string;
  /** From git or for the author of the plugin, in English. */
  detail?: string;
}

export interface PluginInstallerState {
  form: 'address' | 'folder' | null;
  address: string;
  version: string;
  folder: string;
  /** Fetched and shown to the user, not installed yet. */
  staged: PluginStagedInstallDTO | null;
  checks: Record<string, PluginUpdateCheckDTO>;
  /** The waiting update as the user sees it. A refresh must not change it. */
  reviewing: { plugin: PluginRuntimeSnapshotDTO; preview: PluginInstallPreviewDTO } | null;
  removing: PluginRuntimeSnapshotDTO | null;
  deleteData: boolean;
  problem: PluginProblem | null;
  notice: string | null;
}

export type PluginInstallerAction =
  | { type: 'toggle_form'; form: 'address' | 'folder' }
  | { type: 'edit'; field: 'address' | 'version' | 'folder'; value: string }
  | { type: 'started' }
  | { type: 'staged'; staged: PluginStagedInstallDTO }
  | { type: 'close_staged' }
  | { type: 'checked'; checks: PluginUpdateCheckDTO[]; notice: string }
  | { type: 'review_update'; plugin: PluginRuntimeSnapshotDTO }
  | { type: 'close_review' }
  | { type: 'ask_remove'; plugin: PluginRuntimeSnapshotDTO }
  | { type: 'set_delete_data'; value: boolean }
  | { type: 'close_remove' }
  /** The plugin is now what the notice says, so an older check says nothing about it. */
  | { type: 'done'; pluginId: string; notice: string | null }
  | { type: 'failed'; problem: PluginProblem }
  | { type: 'dismiss' };

export const INITIAL_INSTALLER_STATE: PluginInstallerState = {
  form: null,
  address: '',
  version: '',
  folder: '',
  staged: null,
  checks: {},
  reviewing: null,
  removing: null,
  deleteData: false,
  problem: null,
  notice: null,
};

export function pluginInstallerReducer(state: PluginInstallerState, action: PluginInstallerAction): PluginInstallerState {
  switch (action.type) {
    case 'toggle_form':
      return { ...state, form: state.form === action.form ? null : action.form, problem: null, notice: null };
    case 'edit':
      return { ...state, [action.field]: action.value, problem: null };
    case 'started':
    case 'dismiss':
      return { ...state, problem: null, notice: null };
    case 'staged':
      return { ...state, staged: action.staged };
    case 'close_staged':
      return { ...state, staged: null };
    case 'checked':
      return {
        ...state,
        checks: Object.fromEntries(action.checks.map((check) => [check.plugin_id, check])),
        notice: action.notice,
      };
    case 'review_update':
      return action.plugin.waiting_update
        ? { ...state, reviewing: { plugin: action.plugin, preview: action.plugin.waiting_update } }
        : state;
    case 'close_review':
      return { ...state, reviewing: null };
    case 'ask_remove':
      return { ...state, removing: action.plugin, deleteData: false };
    case 'set_delete_data':
      return { ...state, deleteData: action.value };
    case 'close_remove':
      return { ...state, removing: null };
    case 'done': {
      const { [action.pluginId]: _old, ...checks } = state.checks;
      return {
        ...state,
        form: null,
        address: '',
        version: '',
        folder: '',
        staged: null,
        reviewing: null,
        checks,
        problem: null,
        notice: action.notice,
      };
    }
    case 'failed':
      return { ...state, staged: null, reviewing: null, problem: action.problem, notice: null };
    default:
      return state;
  }
}

/** Says what a preview wants in the shape of the approval dialog. */
export function reviewOf(preview: PluginInstallPreviewDTO, enabled = true): ReviewedPlugin {
  const { id, name, version } = preview.manifest;
  return { id, name, version, enabled, approval: preview.approval, access: preview.access };
}

/** What the user has to know about a plugin before allowing it, besides the rights it lists. */
export function approvalRisks({ approval, access }: Pick<ReviewedPlugin, 'approval' | 'access'>) {
  const { origin, changes, kind } = approval;
  return {
    unnamedCommit: origin.kind === 'git' && Boolean(origin.commit) && !origin.tag && !origin.branch,
    tagMoved: (changes ?? []).some((change) => change.kind === 'tag_moved'),
    keychain: access.level === 'trusted-process',
    development: origin.kind === 'dev' && (access.processes?.length ?? 0) > 0,
    laterVersions: origin.kind === 'git' && kind === 'required',
  };
}

/** The name of a version with its commit: "v1.2.0 (1a2b3c4d5e)" or "main (1a2b3c4d5e)". */
export function releaseLabel({ tag, branch, commit }: Partial<PluginReleaseDTO>): string {
  const short = commit?.slice(0, 10) ?? '';
  const name = tag || branch;
  return name ? `${name} (${short})` : short;
}

/** The update that a check found, unless it is in place already. */
export function availableUpdate(plugin: PluginRuntimeSnapshotDTO, check?: PluginUpdateCheckDTO): PluginReleaseDTO | null {
  if (check?.state !== 'available' || !check.latest || plugin.waiting_update) return null;
  return check.latest.commit === plugin.approval.origin.commit ? null : check.latest;
}

/** For these codes the text alone does not say what to do. */
const CODES_WITH_DETAIL = [
  'no_access',
  'host_unreachable',
  'fetch_failed',
  'too_large',
  'has_submodule',
  'unsafe_files',
  'invalid_plugin',
  'needs_newer_conduit',
  'id_changed',
  'invalid_folder',
  'not_saved',
];

export function installProblem(locale: Locale, code: string | undefined, message: string | undefined): PluginProblem {
  const key = `plugins.installError.${code}`;
  const text = t(locale, key);
  if (!code || text === key) return { text: message || code || '' };
  return { text, detail: message && message !== code && CODES_WITH_DETAIL.includes(code) ? message : undefined };
}

export function installProblemOf(locale: Locale, error: unknown): PluginProblem {
  const message = error instanceof Error ? error.message : String(error);
  return installProblem(locale, error instanceof DaemonAPIError ? error.code : undefined, message);
}
