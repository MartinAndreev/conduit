import { pushToast } from '@/shared/ui/toast';
import { copyText } from '@/shared/lib/clipboard';
import { createRateLimit } from '../model/panelMessages';
import type { PanelSessionApi } from '../api/panelSessions';
import { PanelCommandError } from './panelConnection';

export interface PanelConfirmRequest {
  title: string;
  text: string;
  confirmLabel?: string;
  danger: boolean;
}

export interface PanelCommandHost {
  session: PanelSessionApi;
  pluginName: string;
  confirm: (request: PanelConfirmRequest) => Promise<boolean>;
  /** Shows the address and asks the human how to open it. */
  openLink: (url: string) => Promise<boolean>;
  /** Puts the text in the message box. It is never sent. */
  compose?: (text: string) => void;
}

const DAEMON_COMMANDS = new Set(['files.read', 'backend.call', 'backend.cancel', 'storage.get', 'storage.set']);
const TOASTS = { info: 'info', success: 'success', warning: 'error', danger: 'error', error: 'error' } as const;

function text(params: Record<string, unknown>, name: string, max: number): string {
  const value = params[name];
  if (typeof value !== 'string' || !value.trim()) {
    throw new PanelCommandError('invalid_params', `"${name}" must be a text.`);
  }
  if (value.length > max) throw new PanelCommandError('invalid_params', `"${name}" is longer than ${max} characters.`);
  return value;
}

function webAddress(value: string): string {
  try {
    const url = new URL(value);
    if (url.protocol === 'http:' || url.protocol === 'https:') return url.href;
  } catch {
    // Not an address; the same answer as for a wrong one.
  }
  throw new PanelCommandError('invalid_params', 'Only http and https addresses can be opened.');
}

/** The commands of a panel. What needs a permission is always decided by the daemon. */
export function createPanelCommands(host: PanelCommandHost) {
  const allowToast = createRateLimit(3, 0.5);

  return async (command: string, params: Record<string, unknown>): Promise<unknown> => {
    if (DAEMON_COMMANDS.has(command)) return host.session.call(command, params);
    switch (command) {
      case 'clipboard.write': {
        const value = text(params, 'text', 1_000_000);
        await host.session.check(command);
        await copyText(value);
        return null;
      }
      case 'chat.compose': {
        const value = text(params, 'text', 100_000);
        await host.session.check(command);
        if (!host.compose) throw new PanelCommandError('not_available', 'There is no message box here.');
        host.compose(value);
        return null;
      }
      case 'openExternal': {
        const value = text(params, 'url', 4000);
        return { ok: await host.openLink(webAddress(value)) };
      }
      case 'ui.toast': {
        const description = text(params, 'text', 500);
        if (!allowToast()) throw new PanelCommandError('rate_limited', 'Too many notices.');
        const variant = Object.hasOwn(TOASTS, String(params.tone)) ? TOASTS[params.tone as keyof typeof TOASTS] : 'info';
        pushToast({ title: host.pluginName, description, variant });
        return null;
      }
      case 'ui.confirm':
        return {
          ok: await host.confirm({
            title: text(params, 'title', 200),
            text: typeof params.text === 'string' ? params.text.slice(0, 2000) : '',
            confirmLabel: typeof params.confirm_label === 'string' ? params.confirm_label.slice(0, 40) : undefined,
            danger: params.danger === true,
          }),
        };
      default:
        throw new PanelCommandError('unknown_command', `Unknown command "${command.slice(0, 80)}".`);
    }
  };
}
