import { describe, expect, it } from 'vitest';
import type { PluginConnectionsSpecDTO } from '@/shared/api/types';
import {
  connectionDialogReducer,
  connectionInput,
  connectionProblems,
  visibleFields,
  NAME,
  type ConnectionDialogAction,
} from './connections';
import { runningDatabasePlugin, sampleConnections } from './samples';

const spec: PluginConnectionsSpecDTO = runningDatabasePlugin.manifest.backend!.connections!;
const [staging] = sampleConnections;

function draftAfter(...actions: ConnectionDialogAction[]) {
  const state = actions.reduce(connectionDialogReducer, null);
  if (state?.kind !== 'edit') throw new Error('no editor');
  return state;
}

describe('connection drafts', () => {
  it('starts with the defaults of the plugin', () => {
    const { draft } = draftAfter({ type: 'add', spec });
    expect(draft).toEqual({
      name: '',
      values: { host: '', port: '5432', ssl_mode: '', pooled: false },
      secrets: {},
    });
    expect(connectionProblems(spec, draft, null, [])).toEqual({ [NAME]: 'missing', host: 'missing', password: 'missing' });
  });

  it('sends typed values and only the secrets that were touched', () => {
    const { draft } = draftAfter(
      { type: 'edit', spec, connection: staging },
      { type: 'set_value', id: 'port', value: ' 6000 ' },
      { type: 'set_value', id: 'ssl_mode', value: '' },
      { type: 'set_secret', id: 'client_key', value: '' },
      { type: 'set_secret', id: 'password', value: 'typed' },
      { type: 'set_secret', id: 'password' },
    );
    expect(connectionInput(spec, draft)).toEqual({
      name: 'Staging',
      fields: { host: 'staging.example.com', port: 6000, pooled: true },
      secrets: { client_key: '' },
    });
    expect(connectionProblems(spec, draft, staging, sampleConnections)).toEqual({});
  });

  it.each([
    ['a name that is used', { type: 'set_name', name: ' production ' }, { [NAME]: 'taken' }],
    ['a wrong number', { type: 'set_value', id: 'port', value: '5432a' }, { port: 'number' }],
    ['a short secret', { type: 'set_secret', id: 'client_key', value: 'abc' }, { client_key: 'short' }],
    ['a required secret that is removed', { type: 'set_secret', id: 'password', value: '' }, { password: 'missing' }],
  ] satisfies Array<[string, ConnectionDialogAction, object]>)('finds %s', (_name, action, problems) => {
    const { draft } = draftAfter({ type: 'edit', spec, connection: staging }, action);
    expect(connectionProblems(spec, draft, staging, sampleConnections)).toEqual(problems);
  });

  it('asks only for the fields of the chosen kind and sends only them', () => {
    const only = (value: string) => ({ field: 'kind', value });
    const both: PluginConnectionsSpecDTO = {
      fields: [
        { id: 'kind', label: 'Kind', type: 'select', required: true, default: 'file', options: [{ value: 'file', label: 'File' }, { value: 'server', label: 'Server' }] },
        { id: 'path', label: 'Path', type: 'text', required: true, show_when: only('file') },
        { id: 'port', label: 'Port', type: 'number', default: 5432, show_when: only('server') },
        { id: 'password', label: 'Password', type: 'secret', required: true, show_when: only('server') },
      ],
    };
    const state = connectionDialogReducer(null, { type: 'add', spec: both });
    if (state?.kind !== 'edit') throw new Error('no form');
    const draft = { ...state.draft, name: 'a' };
    expect(connectionProblems(both, draft, null, [])).toEqual({ path: 'missing' });
    expect(connectionInput(both, { ...draft, values: { ...draft.values, path: '/a.db' } }).fields).toEqual({ kind: 'file', path: '/a.db' });
    const server = { ...draft, values: { ...draft.values, kind: 'server' } };
    expect(connectionProblems(both, server, null, [])).toEqual({ password: 'missing' });
  });

  it('shows a field for each of several choices', () => {
    const servers: PluginConnectionsSpecDTO = {
      fields: [
        { id: 'kind', label: 'Kind', type: 'select', options: ['postgres', 'mysql', 'sqlite'].map((value) => ({ value, label: value })) },
        { id: 'host', label: 'Host', type: 'text', show_when: { field: 'kind', values: ['postgres', 'mysql'] } },
      ],
    };
    const shown = (kind: string) => visibleFields(servers, { name: 'a', values: { kind, host: 'db' }, secrets: {} }).map(({ id }) => id);
    expect(shown('postgres')).toEqual(['kind', 'host']);
    expect(shown('mysql')).toEqual(['kind', 'host']);
    expect(shown('sqlite')).toEqual(['kind']);
  });

  it('does not keep a choice that the plugin no longer offers', () => {
    const old = { ...staging, fields: { ...staging.fields, ssl_mode: 'gone', removed_field: 'x' } };
    const { draft } = draftAfter({ type: 'edit', spec, connection: old });
    expect(connectionInput(spec, draft).fields).toEqual({ host: 'staging.example.com', port: 5433, pooled: true });
  });
});
