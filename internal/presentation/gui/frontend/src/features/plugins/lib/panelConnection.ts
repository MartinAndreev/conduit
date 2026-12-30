import type { HostTheme } from '@/shared/lib/hostTheme';
import { DaemonAPIError } from '@/shared/api/http';
import {
  createRateLimit,
  readFrameMessage,
  type HostMessage,
  type InitMessage,
  type PanelInput,
  type PanelProblem,
} from '../model/panelMessages';
import { jsonSize, PANEL_LIMITS } from '../model/panelTree';
import type { PanelLog } from './panelLog';

/** An error whose code and text the plugin may see. */
export class PanelCommandError extends Error {
  constructor(
    readonly code: string,
    message: string,
  ) {
    super(message);
  }
}

export interface PanelConnectionOptions {
  kind: 'components' | 'html';
  log: PanelLog;
  runCommand: (command: string, params: Record<string, unknown>) => Promise<unknown>;
  onReady: () => void;
  onRender: (root: unknown) => void;
  onTooBig: () => void;
  onProblem: (problem: PanelProblem) => void;
  onUnresponsive: () => void;
  onFlood: () => void;
  onResize?: (height: number) => void;
}

const MAX_RUNNING_CALLS = 32;
/** After so many messages over the limit the panel is stopped, because reading them alone takes the time of the app. */
const MAX_DROPPED = 2000;

/** Speaks with one frame through one port. Everything that comes from the frame is checked here. */
export class PanelConnection {
  private port: MessagePort | null = null;
  private runningCalls = 0;
  private dropped = 0;
  private readonly allow = createRateLimit(400, 200);

  constructor(private readonly options: PanelConnectionOptions) {}

  /** Gives the frame its port. A frame gets one only once. */
  connect(frame: Window, init: Omit<InitMessage, 'conduit' | 'type'>) {
    if (this.port) return;
    const channel = new MessageChannel();
    this.port = channel.port1;
    this.port.onmessage = (event: MessageEvent) => this.receive(event.data);
    const { input, transfer } = ownCopy(init.input);
    const message: InitMessage = { conduit: 1, type: 'init', ...init, input };
    // The origin of a sandboxed frame is "null", which can't be named here. The window is the one we made.
    frame.postMessage(message, '*', [channel.port2, ...transfer]);
  }

  sendEvent(handler: string, args: unknown[]) {
    this.send({ type: 'event', handler, args });
  }

  sendTheme(theme: HostTheme) {
    this.send({ type: 'theme', theme });
  }

  /** What the process of the plugin sent to its panels. */
  sendBackendEvent(name: string, data: unknown) {
    this.send({ type: 'backend', name, data });
  }

  sendInput(given: PanelInput) {
    const { input, transfer } = ownCopy(given);
    if (input) this.send({ type: 'input', input }, transfer);
  }

  close() {
    this.send({ type: 'stop' });
    const { port } = this;
    this.port = null;
    if (!port) return;
    port.onmessage = null;
    port.close();
  }

  private send(message: HostMessage, transfer: Transferable[] = []) {
    this.port?.postMessage(message, transfer);
  }

  private receive(data: unknown) {
    const { kind, log } = this.options;
    if (!this.allow()) {
      this.dropped++;
      log.warnOnce('The panel sends too many messages. Some of them are ignored.');
      if (this.dropped > MAX_DROPPED) this.options.onFlood();
      return;
    }
    const message = readFrameMessage(data);
    const size = jsonSize(data, PANEL_LIMITS.bytes);
    if (size === null || size > PANEL_LIMITS.bytes) {
      const reason = size === null ? 'is not plain JSON or is nested too deep' : `is larger than ${PANEL_LIMITS.bytes} bytes`;
      log.warnOnce(`A message of type ${message?.type ?? 'unknown'} ${reason}. It is ignored.`);
      if (message?.type === 'render') this.options.onTooBig();
      if (message?.type === 'call') this.fail(message.id, 'invalid_params', `The message ${reason}.`);
      return;
    }
    if (!message) {
      log.warnOnce('The panel sent a message that Conduit does not know. It is ignored.');
      return;
    }
    switch (message.type) {
      case 'ready':
        return this.options.onReady();
      case 'log':
        return log.add(message.level, message.text);
      case 'error':
        log.add('error', message.problem.stack || message.problem.message);
        return this.options.onProblem(message.problem);
      case 'call':
        return void this.call(message.id, message.command, message.params);
      case 'render':
        if (kind === 'components') return this.options.onRender(message.root);
        break;
      case 'unresponsive':
        if (kind === 'components') return this.options.onUnresponsive();
        break;
      case 'resize':
        if (kind === 'html') return this.options.onResize?.(message.height);
    }
    log.warnOnce(`A panel of kind ${kind} can't send ${message.type}. It is ignored.`);
  }

  private async call(id: string | number, command: string, params: Record<string, unknown>) {
    if (this.runningCalls >= MAX_RUNNING_CALLS) {
      this.fail(id, 'too_many_calls', `More than ${MAX_RUNNING_CALLS} calls at the same time.`);
      return;
    }
    this.runningCalls++;
    try {
      this.send({ type: 'result', id, result: (await this.options.runCommand(command, params)) ?? null });
    } catch (error) {
      if (error instanceof PanelCommandError || error instanceof DaemonAPIError) {
        this.fail(id, error.code, error.message);
      } else {
        this.fail(id, 'failed', 'The command failed.');
        this.options.log.add('error', `${command}: ${error instanceof Error ? error.message : String(error)}`);
      }
    } finally {
      this.runningCalls--;
    }
  }

  private fail(id: string | number, code: string, message: string) {
    this.send({ type: 'result', id, error: { code, message } });
  }
}

/** Bytes are moved to the frame and not copied by the browser, so the app has to give away its own copy. */
function ownCopy(input?: PanelInput): { input?: PanelInput; transfer: Transferable[] } {
  if (!input || typeof input.content === 'string') return { input, transfer: [] };
  const content = input.content.slice(0);
  return { input: { ...input, content }, transfer: [content] };
}
