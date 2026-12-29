import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';
import { t } from '@/shared/lib/i18n';
import { databaseUpdateCheck, gitDatabasePlugin, stagedDatabase, waitingDatabasePlugin } from './samples';
import {
  availableUpdate,
  INITIAL_INSTALLER_STATE,
  installProblem,
  pluginInstallerReducer,
  releaseLabel,
  type PluginInstallerAction,
} from './installer';

const after = (...actions: PluginInstallerAction[]) => actions.reduce(pluginInstallerReducer, INITIAL_INSTALLER_STATE);

describe('plugin installer state', () => {
  it('keeps what was typed when the fetch fails, and clears it when the plugin is installed', () => {
    const typed: PluginInstallerAction[] = [
      { type: 'toggle_form', form: 'address' },
      { type: 'edit', field: 'address', value: 'https://example.com/a' },
    ];
    const failed = after(...typed, { type: 'failed', problem: { text: 'no' } });
    expect(failed).toMatchObject({ form: 'address', address: 'https://example.com/a', problem: { text: 'no' } });
    const done = after(...typed, { type: 'staged', staged: stagedDatabase }, { type: 'done', pluginId: 'acme.database', notice: 'ok' });
    expect(done).toEqual({ ...INITIAL_INSTALLER_STATE, notice: 'ok' });
  });

  it('forgets the check of a plugin that was updated', () => {
    const checked: PluginInstallerAction = { type: 'checked', checks: [databaseUpdateCheck], notice: '' };
    expect(after(checked).checks['acme.database']).toBe(databaseUpdateCheck);
    expect(after(checked, { type: 'done', pluginId: 'acme.database', notice: null }).checks).toEqual({});
  });

  it('never keeps the choice to delete data for the next plugin', () => {
    const ask: PluginInstallerAction = { type: 'ask_remove', plugin: gitDatabasePlugin };
    expect(after(ask, { type: 'set_delete_data', value: true }, { type: 'close_remove' }, ask).deleteData).toBe(false);
  });
});

describe('updates', () => {
  it('offers one only while it is not in place', () => {
    expect(availableUpdate(gitDatabasePlugin, databaseUpdateCheck)?.tag).toBe('v1.2.0');
    expect(availableUpdate(waitingDatabasePlugin, databaseUpdateCheck)).toBeNull();
    const installed = { ...databaseUpdateCheck, latest: gitDatabasePlugin.approval.origin as { commit: string } };
    expect(availableUpdate(gitDatabasePlugin, installed)).toBeNull();
  });

  it('names a version with its commit', () => {
    expect(releaseLabel({ tag: 'v1.0.0', commit: 'a'.repeat(40) })).toBe('v1.0.0 (aaaaaaaaaa)');
    expect(releaseLabel({ commit: 'a'.repeat(40) })).toBe('aaaaaaaaaa');
  });
});

describe('problems', () => {
  it('has English and Bulgarian words for every code of the daemon', () => {
    const go = readFileSync(resolve(process.cwd(), '../../../plugins/install.go'), 'utf8');
    const codes = [...go.matchAll(/InstallCode = "(\w+)"/g)].map((match) => match[1]);
    expect(codes.length).toBeGreaterThan(20);
    for (const code of codes) {
      const key = `plugins.installError.${code}`;
      expect(t('en', key), code).not.toBe(key);
      expect(t('bg', key), code).not.toBe(t('en', key));
    }
  });

  it('shows the words of git only where they help', () => {
    expect(installProblem('en', 'no_access', 'fatal: Authentication failed').detail).toBe('fatal: Authentication failed');
    expect(installProblem('en', 'invalid_address', 'the address is empty').detail).toBeUndefined();
    expect(installProblem('en', 'something_new', 'It broke')).toEqual({ text: 'It broke' });
  });
});
