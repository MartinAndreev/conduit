import { expect, it } from 'vitest';
import { daemonSamples, daemonScreen, versionLine } from './localDaemon';

it('picks the screen', () => {
  expect(daemonScreen(undefined)).toBe('starting');
  expect(daemonScreen({ state: 'ready', app_version: '1.0.0', can_restart: false })).toBeNull();
  expect(daemonScreen(daemonSamples.outdated)).toBe('outdated');
  expect(daemonScreen(daemonSamples.newer)).toBe('newer');
  expect(daemonScreen(daemonSamples.noProgram)).toBe('failed');
});

it('shows both versions only when they differ', () => {
  expect(versionLine('0.9.1', '0.9.1')).toBe('v0.9.1');
  expect(versionLine(undefined, '0.9.1')).toBe('v0.9.1');
  expect(versionLine('0.9.1', '0.0.0-dev')).toBe('Window v0.9.1 · Daemon v0.0.0-dev');
  expect(versionLine(undefined, undefined)).toBe('');
});
