import type {
  PluginConnectionDTO,
  PluginConnectionFieldDTO,
  PluginConnectionInputDTO,
  PluginConnectionsSpecDTO,
} from '@/shared/api/types';

/** The daemon refuses shorter ones: they cannot be hidden in logs. */
const MIN_SECRET_LENGTH = 4;

export interface ConnectionDraft {
  name: string;
  /** What is typed or chosen in the fields that are not secrets. */
  values: Record<string, string | boolean>;
  /** Only the secrets that the user touched. An empty one is removed on saving. */
  secrets: Record<string, string>;
}

export type ConnectionProblem = 'missing' | 'number' | 'short' | 'taken';

/** The key of the name among the problems. A field id cannot be empty. */
export const NAME = '';

export type ConnectionDialog =
  | { kind: 'edit'; connection: PluginConnectionDTO | null; draft: ConnectionDraft; checked: boolean }
  | { kind: 'write'; connection: PluginConnectionDTO }
  | { kind: 'delete'; connection: PluginConnectionDTO };

export type ConnectionDialogAction =
  | { type: 'add'; spec: PluginConnectionsSpecDTO }
  | { type: 'edit'; spec: PluginConnectionsSpecDTO; connection: PluginConnectionDTO }
  | { type: 'ask_write'; connection: PluginConnectionDTO }
  | { type: 'ask_delete'; connection: PluginConnectionDTO }
  | { type: 'set_name'; name: string }
  | { type: 'set_value'; id: string; value: string | boolean }
  /** Without a value the saved secret stays. */
  | { type: 'set_secret'; id: string; value?: string }
  | { type: 'check' }
  | { type: 'close' };

export function connectionDialogReducer(
  state: ConnectionDialog | null,
  action: ConnectionDialogAction,
): ConnectionDialog | null {
  switch (action.type) {
    case 'add':
      return { kind: 'edit', connection: null, draft: newDraft(action.spec), checked: false };
    case 'edit':
      return {
        kind: 'edit',
        connection: action.connection,
        draft: newDraft(action.spec, action.connection),
        checked: false,
      };
    case 'ask_write':
      return { kind: 'write', connection: action.connection };
    case 'ask_delete':
      return { kind: 'delete', connection: action.connection };
    case 'close':
      return null;
  }
  if (state?.kind !== 'edit') return state;
  const { draft } = state;
  switch (action.type) {
    case 'set_name':
      return { ...state, draft: { ...draft, name: action.name } };
    case 'set_value':
      return { ...state, draft: { ...draft, values: { ...draft.values, [action.id]: action.value } } };
    case 'set_secret': {
      const secrets = { ...draft.secrets };
      if (action.value === undefined) delete secrets[action.id];
      else secrets[action.id] = action.value;
      return { ...state, draft: { ...draft, secrets } };
    }
    case 'check':
      return { ...state, checked: true };
  }
}

function newDraft(spec: PluginConnectionsSpecDTO, connection?: PluginConnectionDTO): ConnectionDraft {
  const values: ConnectionDraft['values'] = {};
  for (const field of spec.fields) {
    if (field.type === 'secret') continue;
    const value = connection ? connection.fields?.[field.id] : field.default;
    values[field.id] = field.type === 'boolean' ? value === true : fitText(field, value);
  }
  return { name: connection?.name ?? '', values, secrets: {} };
}

/** A saved choice that the plugin no longer offers has to be made again. */
function fitText(field: PluginConnectionFieldDTO, value: string | number | boolean | undefined): string {
  const text = value === undefined ? '' : String(value);
  return field.type === 'select' && !field.options?.some((option) => option.value === text) ? '' : text;
}

/** The fields that apply to the choices in the draft. */
export function visibleFields(spec: PluginConnectionsSpecDTO, draft: ConnectionDraft): PluginConnectionFieldDTO[] {
  return spec.fields.filter(({ show_when: when }) => {
    if (!when) return true;
    const chosen = draft.values[when.field];
    return typeof chosen === 'string' && (when.values ?? [when.value]).includes(chosen);
  });
}

/** What is wrong with the draft, by field id. */
export function connectionProblems(
  spec: PluginConnectionsSpecDTO,
  draft: ConnectionDraft,
  connection: PluginConnectionDTO | null,
  connections: PluginConnectionDTO[],
): Record<string, ConnectionProblem> {
  const problems: Record<string, ConnectionProblem> = {};
  const name = draft.name.trim().toLowerCase();
  if (!name) problems[NAME] = 'missing';
  else if (connections.some((other) => other.id !== connection?.id && other.name.toLowerCase() === name)) {
    problems[NAME] = 'taken';
  }
  for (const field of visibleFields(spec, draft)) {
    if (field.type === 'secret') {
      const secret = draft.secrets[field.id];
      const kept = secret === undefined && connection?.secret_fields?.includes(field.id);
      if (secret) {
        if (Array.from(secret.trim()).length < MIN_SECRET_LENGTH) problems[field.id] = 'short';
      } else if (field.required && !kept) problems[field.id] = 'missing';
      continue;
    }
    const value = draft.values[field.id];
    if (typeof value === 'boolean') continue;
    if (!value.trim()) {
      if (field.required) problems[field.id] = 'missing';
    } else if (field.type === 'number' && !Number.isFinite(Number(value))) problems[field.id] = 'number';
  }
  return problems;
}

export function connectionInput(spec: PluginConnectionsSpecDTO, draft: ConnectionDraft): PluginConnectionInputDTO {
  const fields: PluginConnectionInputDTO['fields'] = {};
  for (const { id, type } of visibleFields(spec, draft)) {
    const value = draft.values[id];
    if (typeof value === 'boolean') fields[id] = value;
    else if (value?.trim()) fields[id] = type === 'number' ? Number(value) : value;
  }
  return { name: draft.name.trim(), fields, secrets: draft.secrets };
}
