import { useCallback, useEffect, useLayoutEffect, useMemo, useReducer, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { DaemonAPIError, type DaemonTransport } from '@/shared/api/http';
import { daemonKeys } from '@/shared/api/keys';
import type { Locale, PluginRuntimeSnapshotDTO } from '@/shared/api/types';
import { t } from '@/shared/lib/i18n';
import { onPluginPanelMessage } from '@/shared/lib/pluginMessages';
import { onHostThemeChange, readHostTheme } from '@/shared/lib/hostTheme';
import { openPanelSession, type PanelSessionApi } from '../api/panelSessions';
import { createPanelCommands, type PanelConfirmRequest } from '../lib/panelCommands';
import { PanelCommandError, PanelConnection } from '../lib/panelConnection';
import { PanelLog } from '../lib/panelLog';
import { isUsable } from '../model/contributedPanels';
import type { PanelInput } from '../model/panelMessages';
import { initialPanelState, panelReducer, type PanelPrompt } from '../model/panelState';
import { readPanelTree, reuseUnchanged, type PanelTree } from '../model/panelTree';

const START_TIMEOUT_MS = 15_000;
/** A session that ends again so soon would only make the panel start in a loop. */
const REOPEN_PAUSE_MS = 30_000;
const MAX_PROMPTS = 3;
/** Drawing takes at most a part of the time, also when the panel sends big trees without a pause. */
const DRAW_PAUSE_FACTOR = 3;

export type PanelTarget =
  | { kind: 'panel'; id: string; title: string }
  | { kind: 'renderer'; id: string; title: string; path?: string; loadInput: (api: PanelSessionApi) => Promise<PanelInput> };

export interface UsePluginPanelOptions {
  transport: DaemonTransport | null;
  plugin: PluginRuntimeSnapshotDTO;
  target: PanelTarget;
  /** Changes when the file of a renderer changed: the panel gets the new content without a restart. */
  inputVersion?: string;
  projectId?: string;
  worktreeId?: string;
  locale: Locale;
  visible: boolean;
  onCompose?: (text: string, visible: boolean) => void;
  onResize?: (height: number) => void;
}

function messageOf(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

/** Runs one panel: its session with the daemon, its frame, and everything that both say to each other. */
export function usePluginPanel(options: UsePluginPanelOptions) {
  const { transport, plugin, target, inputVersion, projectId, worktreeId, visible } = options;
  const queryClient = useQueryClient();
  const [state, dispatch] = useReducer(panelReducer, initialPanelState);
  const [attempt, setAttempt] = useState(0);
  const [log] = useState(() => new PanelLog());
  const latest = useRef(options);
  latest.current = options;

  const connection = useRef<PanelConnection | null>(null);
  const run = useRef<{ api: PanelSessionApi; input?: Promise<PanelInput>; inputVersion?: string; loads: number } | null>(null);
  const lastReopen = useRef(-Infinity);
  const answers = useRef(new Map<number, (ok: boolean) => void>());
  const nextPrompt = useRef(1);
  const usable = isUsable(plugin);
  const path = target.kind === 'renderer' ? target.path : undefined;

  const restart = useCallback(() => setAttempt((current) => current + 1), []);

  const drawing = useRef<{ root?: { value: unknown }; timer?: number; frame?: number; tree: PanelTree | null; pause: number }>({
    tree: null,
    pause: 0,
  });
  const draw = useCallback(() => {
    const current = drawing.current;
    // Trees that come in the meantime replace each other, and a hidden panel draws only when it is shown again.
    if (!current.root || current.timer || current.frame || !latest.current.visible) return;
    current.timer = window.setTimeout(() => {
      current.timer = undefined;
      current.frame = requestAnimationFrame(() => {
        current.frame = undefined;
        if (!current.root) return;
        const startedAt = performance.now();
        const { value } = current.root;
        current.root = undefined;
        const tree = reuseUnchanged(current.tree, readPanelTree(value, (text) => log.warnOnce(text)));
        current.tree = tree;
        current.pause = Math.min(1000, (performance.now() - startedAt) * DRAW_PAUSE_FACTOR);
        dispatch({ type: 'tree', tree });
      });
    }, current.pause);
  }, [log]);

  const ask = useCallback(
    (prompt: { kind: 'link'; url: string } | ({ kind: 'confirm' } & PanelConfirmRequest)) =>
      new Promise<boolean>((resolve, reject) => {
        if (answers.current.size >= MAX_PROMPTS) {
          reject(new PanelCommandError('too_many_questions', 'Other questions still wait for an answer.'));
          return;
        }
        const id = nextPrompt.current++;
        answers.current.set(id, resolve);
        dispatch({ type: 'ask', prompt: { ...prompt, id } as PanelPrompt });
      }),
    [],
  );

  const answer = useCallback((id: number, ok: boolean) => {
    answers.current.get(id)?.(ok);
    answers.current.delete(id);
    dispatch({ type: 'answered', id });
  }, []);

  useEffect(() => {
    if (!transport || !usable) return;
    let ended = false;
    let api: PanelSessionApi | null = null;
    let timeout: number | undefined;
    dispatch({ type: 'open' });

    const stop = () => {
      if (ended) return;
      ended = true;
      window.clearTimeout(timeout);
      window.clearTimeout(drawing.current.timer);
      if (drawing.current.frame) cancelAnimationFrame(drawing.current.frame);
      drawing.current = { tree: null, pause: 0 };
      answers.current.clear();
      connection.current?.close();
      connection.current = null;
      run.current = null;
      // The daemon ends the session by itself too, so a failure here changes nothing for the user.
      api?.end().catch(() => {});
    };
    const fail = (reason: Parameters<typeof dispatch>[0] & { type: 'fail' }) => {
      if (ended) return;
      log.add('error', reason.message ?? t(latest.current.locale, `plugins.failure.${reason.reason}`));
      stop();
      dispatch(reason);
    };
    const onSessionEnded = () => {
      if (ended) return;
      void queryClient.invalidateQueries({ queryKey: daemonKeys.plugins() });
      const now = Date.now();
      if (now - lastReopen.current < REOPEN_PAUSE_MS) {
        fail({ type: 'fail', reason: 'session_ended' });
        return;
      }
      lastReopen.current = now;
      log.add('info', 'The session with the daemon ended. The panel starts again.');
      restart();
    };

    const wanted = latest.current.target;
    openPanelSession(transport, plugin.id, {
      ...(wanted.kind === 'panel' ? { panel_id: wanted.id } : { renderer_id: wanted.id, path: wanted.path }),
      project_id: projectId,
      worktree_id: worktreeId,
    })
      .then((opened) => {
        if (ended) {
          opened.api.end().catch(() => {});
          return;
        }
        api = {
          ...opened.api,
          call: async (command, params) => {
            try {
              return await opened.api.call(command, params);
            } catch (error) {
              if (error instanceof DaemonAPIError && error.code === 'session_ended') onSessionEnded();
              throw error;
            }
          },
        };
        const { kind } = opened.session;
        const commands = createPanelCommands({
          session: api,
          pluginName: plugin.name,
          confirm: (request) => ask({ kind: 'confirm', ...request }),
          openLink: (url) => ask({ kind: 'link', url }),
          compose: latest.current.onCompose && ((text) => latest.current.onCompose?.(text, latest.current.visible)),
        });
        connection.current = new PanelConnection({
          kind,
          log,
          runCommand: commands,
          onReady: () => dispatch({ type: 'ready' }),
          onRender: (root) => {
            window.clearTimeout(timeout);
            drawing.current.root = { value: root };
            draw();
          },
          onTooBig: () => dispatch({ type: 'too_big' }),
          onProblem: (problem) => {
            window.clearTimeout(timeout);
            dispatch({ type: 'problem', problem });
          },
          onUnresponsive: () => fail({ type: 'fail', reason: 'unresponsive' }),
          onFlood: () => fail({ type: 'fail', reason: 'flood' }),
          onResize: (height) => latest.current.onResize?.(height),
        });
        const input = wanted.kind === 'renderer' ? wanted.loadInput(api) : undefined;
        input?.catch((error: unknown) => fail({ type: 'fail', reason: 'no_input', message: messageOf(error) }));
        run.current = { api, input, inputVersion: latest.current.inputVersion, loads: 0 };
        // An `html` page may work without ever asking for the port, so only the other kind has to answer.
        if (kind === 'components') {
          timeout = window.setTimeout(() => fail({ type: 'fail', reason: 'timeout' }), START_TIMEOUT_MS);
        }
        dispatch({ type: 'opened', frame: { sessionId: opened.session.session_id, url: opened.frameURL, kind } });
      })
      .catch((error: unknown) => {
        if (ended) return;
        void queryClient.invalidateQueries({ queryKey: daemonKeys.plugins() });
        fail({ type: 'fail', reason: 'not_opened', message: messageOf(error) });
      });

    return stop;
    // Other files of the plugin, another project or another file need a new session.
  }, [
    transport, usable, plugin.id, plugin.name, plugin.approval.content_hash, target.kind, target.id, path,
    projectId, worktreeId, attempt, ask, draw, log, queryClient, restart,
  ]);

  const onFrameLoad = useCallback(
    async (frame: HTMLIFrameElement) => {
      const current = run.current;
      if (!current) return;
      current.loads++;
      if (current.loads > 1) {
        // The page went somewhere else by itself. What is there now did not come from the plugin's session.
        log.add('error', 'The panel tried to open another page.');
        connection.current?.close();
        connection.current = null;
        dispatch({ type: 'fail', reason: 'left_page' });
        return;
      }
      const input = await current.input?.catch(() => null);
      if (run.current !== current || input === null || !frame.contentWindow) return;
      const { target: shown, locale } = latest.current;
      connection.current?.connect(frame.contentWindow, {
        theme: readHostTheme(),
        locale,
        panel: { id: shown.id, title: shown.title },
        input,
      });
      if (state.frame?.kind === 'html') dispatch({ type: 'ready' });
    },
    [log, state.frame?.kind],
  );

  useEffect(() => {
    let last = JSON.stringify(readHostTheme());
    return onHostThemeChange(() => {
      const theme = readHostTheme();
      const next = JSON.stringify(theme);
      if (next === last) return;
      last = next;
      connection.current?.sendTheme(theme);
    });
  }, []);

  useEffect(
    () =>
      onPluginPanelMessage((message) => {
        if (message.plugin_id === plugin.id) connection.current?.sendBackendEvent(message.name, message.data);
      }),
    [plugin.id],
  );

  useEffect(() => {
    const current = run.current;
    const wanted = latest.current.target;
    if (!current || wanted.kind !== 'renderer' || current.inputVersion === inputVersion) return;
    current.inputVersion = inputVersion;
    wanted.loadInput(current.api).then(
      (input) => {
        if (run.current === current && current.inputVersion === inputVersion) connection.current?.sendInput(input);
      },
      (error: unknown) => log.add('error', messageOf(error)),
    );
  }, [inputVersion, log]);

  useLayoutEffect(() => {
    if (visible) draw();
  }, [visible, draw]);

  const emit = useCallback((handler: string, ...args: unknown[]) => connection.current?.sendEvent(handler, args), []);
  // With too many open questions the link does nothing; the user already sees one of them.
  const openLink = useCallback((url: string) => void ask({ kind: 'link', url }).catch(() => {}), [ask]);
  const dismissProblem = useCallback(() => dispatch({ type: 'dismiss_problem' }), []);
  const crash = useCallback((error: Error) => {
    log.add('error', `The app could not draw the panel: ${error.message}`);
    dispatch({ type: 'fail', reason: 'crashed', message: error.message });
  }, [log]);

  return useMemo(
    () => ({ state, usable, log, restart, onFrameLoad, emit, openLink, answer, dismissProblem, crash }),
    [state, usable, log, restart, onFrameLoad, emit, openLink, answer, dismissProblem, crash],
  );
}
