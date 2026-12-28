import { describe, expect, it } from 'vitest';
import { t } from '@/shared/lib/i18n';
import { updateSamples } from './samples';
import { downloadPercent, shortVersion, updateNotice } from './updates';

describe('updates model', () => {
  it('shortens the version of a build from source', () => {
    expect(shortVersion('0.8.1')).toBe('v0.8.1');
    expect(shortVersion('0.0.0-dev+1a2b3c4')).toBe('dev');
    expect(shortVersion('0.8.1', true)).toBe('dev');
    expect(shortVersion(undefined)).toBe('');
  });

  it('gives a percent only for a known size', () => {
    expect(downloadPercent({ phase: 'downloading', downloaded: 5, total: 0 })).toBeNull();
    expect(downloadPercent({ phase: 'downloading', downloaded: 999, total: 1000 })).toBe(99);
    expect(downloadPercent({ phase: 'downloading', downloaded: 2000, total: 1000 })).toBe(100);
  });

  it('stays quiet when there is nothing to do', () => {
    expect(updateNotice(undefined)).toBe('none');
    expect(updateNotice(updateSamples.upToDate)).toBe('none');
    expect(updateNotice(updateSamples.offline)).toBe('none');
    expect(updateNotice(updateSamples.checking)).toBe('checking');
    expect(updateNotice({ ...updateSamples.available, checking: true })).toBe('available');
    expect(updateNotice(updateSamples.ready)).toBe('ready');
    expect(updateNotice(updateSamples.restarting)).toBe('updating');
    expect(updateNotice(updateSamples.failed)).toBe('failed');
  });

  // The codes come from internal/updates/types.go.
  it('has a text in both languages for every reason', () => {
    const problems =
      'offline rate_limited unavailable too_large checksum bad_package wrong_program signature not_writable disk_full busy window_open unsaved_files not_started interrupted internal';
    const manual =
      'source_build cli_only unknown_layout translocated disk_image not_writable no_package no_desktop';
    const keys = [
      ...problems.split(' ').map((code) => `updates.problem.${code}`),
      ...manual.split(' ').map((code) => `updates.manual.${code}`),
    ];
    for (const key of keys) {
      expect(t('en', key), key).not.toBe(key);
      expect(t('bg', key), key).not.toBe(t('en', key));
    }
  });
});
