import { beforeEach, describe, expect, it, vi } from 'vitest';
import type * as FrameScript from '../../../../../../../pluginsinfra/panelbundle/runtime/frame';
import type * as BootScript from '../../../../../../../pluginsinfra/panelbundle/runtime/html-boot';
import type * as HTMLRuntime from '../../../../../../../pluginsinfra/panelbundle/runtime/html';
import type * as WorkerScript from '../../../../../../../pluginsinfra/panelbundle/runtime/worker';
import type { ToFrame } from '../../../../../../../pluginsinfra/panelbundle/runtime/panel';
import { mapStack, SourceMap } from '../../../../../../../pluginsinfra/panelbundle/runtime/stack';

// Makes tsc read the scripts that only run in a frame or a worker.
export type Scripts = [typeof FrameScript, typeof BootScript, typeof HTMLRuntime, typeof WorkerScript];

type Json = any;

async function setup() {
  vi.resetModules();
  const panel = await import('../../../../../../../pluginsinfra/panelbundle/runtime/panel');
  const hooks = await import('../../../../../../../pluginsinfra/panelbundle/runtime/render');
  const { jsx, jsxs, Fragment } = await import('../../../../../../../pluginsinfra/panelbundle/runtime/jsx');
  const sent: ToFrame[] = [];
  panel.connect((message) => sent.push(JSON.parse(JSON.stringify(message))));
  const of = <T extends ToFrame['type']>(type: T) => sent.filter((message) => message.type === type) as Extract<ToFrame, { type: T }>[];
  return {
    ...panel,
    ...hooks,
    jsx: jsx as (type: unknown, props: Json, key?: unknown) => Json,
    jsxs: jsxs as (type: unknown, props: Json, key?: unknown) => Json,
    Fragment,
    sent,
    of,
    root: () => of('render').at(-1)?.root as Json,
    show(App: () => unknown, input: unknown = null) {
      panel.definePanel(App);
      panel.receive({ type: 'init', theme: { colorScheme: 'dark', vars: {} }, input });
    },
    event: (handler: { $handler: string }, ...args: unknown[]) => panel.receive({ type: 'event', handler: handler.$handler, args }),
    settle: () => vi.advanceTimersByTimeAsync(50),
  };
}

let ui: Awaited<ReturnType<typeof setup>>;

beforeEach(async () => {
  vi.useFakeTimers();
  ui = await setup();
  return () => vi.useRealTimers();
});

describe('panel runtime', () => {
  it('renders components to the JSON tree', () => {
    const { jsx, jsxs, Fragment } = ui;
    const Name = ({ name }: { name: string }) => jsxs(Fragment, { children: ['Hi ', name] });
    ui.show(() =>
      jsxs('Stack', {
        gap: 'md',
        align: undefined,
        children: [jsx('Text', { children: jsx(Name, { name: 'Ann' }) }), false, null, 7, jsx('Separator', {})],
      }),
    );
    expect(ui.root()).toEqual({
      type: 'Stack',
      key: '0',
      props: { gap: 'md' },
      children: [{ type: 'Text', key: '0', children: ['Hi ', 'Ann'] }, 7, { type: 'Separator', key: '4' }],
    });
  });

  it('renders nodes inside props and keeps other functions out', () => {
    const { jsx } = ui;
    const Cell = () => jsx('Badge', { children: 'ok' });
    ui.show(() =>
      jsx('Table', {
        columns: [{ id: 'a', header: 'A' }],
        rows: [{ id: '1', cells: { a: jsx(Cell, {}), b: ['x', jsx('Icon', { name: 'star' }, 'i')], c: null } }],
        onOpen: () => {},
        unknown: () => {},
      }),
    );
    const { props } = ui.root();
    expect(props.rows[0].cells.a).toEqual({ type: 'Badge', key: '0', children: ['ok'] });
    expect(props.rows[0].cells.b).toEqual({ type: 'Fragment', children: ['x', { type: 'Icon', key: '0/$i', props: { name: 'star' } }] });
    expect(props.rows[0].cells.c).toBeNull();
    expect(props.onOpen).toEqual({ $handler: expect.any(String) });
    expect(props.unknown).toBeNull();
  });

  it('does not count the plain text of a table, but counts the elements in it', () => {
    const { jsx } = ui;
    const table = (cell: () => unknown) =>
      jsx('Table', {
        columns: [{ id: 'a', header: 'A' }],
        rows: Array.from({ length: 6000 }, (_, row) => ({ id: String(row), cells: { a: cell() } })),
      });
    ui.show(() => table(() => 'text'));
    expect(ui.root().props.rows).toHaveLength(6000);
    ui.show(() => table(() => jsx('Badge', { children: 'ok' })));
    expect(JSON.stringify(ui.sent)).toContain('more than 5000 components');
  });

  it('puts several state changes in one render and keeps handler ids', async () => {
    const { jsx, useState } = ui;
    let renders = 0;
    ui.show(() => {
      renders++;
      const [count, setCount] = useState(0);
      return jsx('Button', {
        onClick: () => {
          setCount((n) => n + 1);
          setCount((n) => n + 1);
        },
        children: count,
      });
    });
    const { onClick } = ui.root().props;
    ui.event(onClick);
    ui.event(onClick);
    await ui.settle();
    expect(renders).toBe(2);
    expect(ui.root().children).toEqual([4]);
    expect(ui.root().props.onClick).toEqual(onClick);
    expect(ui.of('render').map((message) => message.version)).toEqual([1, 2]);
  });

  it('hears what the process sends, with the newest listener and only while it is drawn', async () => {
    const { jsx, useState, useBackendEvent, receive } = ui;
    const heard: unknown[] = [];
    const Listener = ({ step }: { step: number }) => {
      useBackendEvent('progress', (data) => heard.push([step, data]));
      return null;
    };
    ui.show(() => {
      const [step, setStep] = useState(1);
      return jsx('Button', { onClick: () => setStep((n) => n + 1), children: step < 3 && jsx(Listener, { step }) });
    });
    await ui.settle();
    const send = (name: string, data: unknown) => receive({ type: 'backend', name, data });
    send('progress', 'a');
    send('other', 'x');
    ui.event(ui.root().props.onClick);
    await ui.settle();
    send('progress', 'b');
    ui.event(ui.root().props.onClick);
    await ui.settle();
    send('progress', 'c');
    expect(heard).toEqual([[1, 'a'], [2, 'b']]);
  });

  it('sends nothing when the tree did not change', async () => {
    const { jsx, useState } = ui;
    ui.show(() => {
      const [, setHidden] = useState(0);
      return jsx('Button', { onClick: () => setHidden((n) => n + 1) });
    });
    ui.event(ui.root().props.onClick);
    await ui.settle();
    expect(ui.of('render')).toHaveLength(1);
  });

  it('keeps the state of list items by key and the keys of their neighbours', async () => {
    const { jsx, jsxs, useState } = ui;
    let mounted = 0;
    const Item = ({ id }: { id: string }) => {
      const [number] = useState(() => ++mounted);
      return jsx('Badge', { children: `${id}${number}` });
    };
    let setItems!: (items: string[]) => void;
    ui.show(() => {
      const [items, set] = useState(['a', 'b', 'c']);
      setItems = set;
      return jsxs('Stack', { children: [items.map((id) => jsx(Item, { id }, id)), jsx('Input', {})] });
    });
    const texts = () => ui.root().children.map((node: Json) => node.children?.[0]);
    expect(texts()).toEqual(['a1', 'b2', 'c3', undefined]);
    const inputKey = ui.root().children[3].key;
    setItems(['c', 'a']);
    await ui.settle();
    expect(texts()).toEqual(['c3', 'a1', undefined]);
    expect(ui.root().children[2]).toEqual({ type: 'Input', key: inputKey });
    expect(ui.of('log')).toEqual([]);
  });

  it('warns once about lists without keys', async () => {
    const { jsx, useState } = ui;
    let rerender!: (n: number) => void;
    ui.show(() => {
      const [n, set] = useState(0);
      rerender = set;
      return jsx('Stack', { children: [jsx('Text', { children: n }), jsx('Text', {})] });
    });
    rerender(1);
    await ui.settle();
    expect(ui.of('log')).toEqual([{ type: 'log', level: 'warn', text: expect.stringContaining('need a key') }]);
  });

  it('runs effects after the render, inner ones first, and cleans up', async () => {
    const { jsx, useEffect, useState } = ui;
    const steps: string[] = [];
    const Inner = ({ id }: { id: number }) => {
      useEffect(() => {
        steps.push(`inner ${id}`);
        return () => void steps.push(`inner ${id} gone`);
      }, [id]);
      return null;
    };
    let set!: (id: number) => void;
    ui.show(() => {
      const [id, setId] = useState(1);
      set = setId;
      useEffect(() => void steps.push(`outer after ${ui.of('render').length} render`), []);
      return id ? jsx(Inner, { id }) : 'none';
    });
    set(2);
    await ui.settle();
    set(0);
    await ui.settle();
    expect(steps).toEqual(['inner 1', 'outer after 1 render', 'inner 1 gone', 'inner 2', 'inner 2 gone']);
  });

  it('keeps the state of new components that change it while they render', () => {
    const { jsx, useState } = ui;
    const Child = () => {
      const [ready, setReady] = useState(false);
      if (!ready) setReady(true);
      return ready ? 'ready' : 'wait';
    };
    ui.show(() => jsx(Child, {}));
    expect(ui.root()).toBe('ready');
  });

  it('stops a component that never stops rendering', () => {
    ui.show(() => {
      const [n, set] = ui.useState(0);
      set(n + 1);
      return n;
    });
    expect(ui.of('error')[0].message).toContain('Too many renders');
  });

  it('memoizes values and keeps refs', async () => {
    const { useMemo, useReducer, useRef } = ui;
    const created = vi.fn(() => ({}));
    let add!: (n: number) => void;
    ui.show(() => {
      const [n, dispatch] = useReducer((state: number, by: number) => state + by, 5);
      add = dispatch;
      const ref = useRef(0);
      ref.current++;
      useMemo(created, []);
      return `${n} ${ref.current}`;
    });
    add(2);
    await ui.settle();
    expect(ui.root()).toBe('7 2');
    expect(created).toHaveBeenCalledTimes(1);
  });

  it('reports errors of renders, handlers and effects, and goes on', async () => {
    const { jsx, useEffect, useState } = ui;
    ui.show(() => {
      const [broken, setBroken] = useState(false);
      useEffect(() => {
        throw new Error('in effect');
      }, []);
      if (broken) throw new TypeError('in render');
      return jsx('Menu', {
        onSelect: (id: string) => {
          if (id === 'sync') throw new Error('in handler');
          if (id === 'async') return Promise.reject(new Error('in promise'));
          setBroken(true);
        },
      });
    });
    const { onSelect } = ui.root().props;
    ui.event(onSelect, 'sync');
    ui.event(onSelect, 'async');
    ui.event(onSelect, 'render');
    await ui.settle();
    expect(ui.of('error').map((error) => error.message)).toEqual(['in effect', 'in handler', 'in promise', 'TypeError: in render']);
  });

  it('limits the number and the depth of components', async () => {
    const { jsx } = ui;
    ui.show(() => Array.from({ length: 5001 }, (_, i) => jsx('Text', {}, i)));
    expect(ui.of('error')[0].message).toContain('more than 5000 components');

    ui = await setup();
    let deep: unknown = 'x';
    for (let i = 0; i < 40; i++) deep = ui.jsx('Stack', { children: deep });
    ui.show(() => deep);
    expect(ui.of('error')[0].message).toContain('more than 32 components inside each other');
  });

  it('follows the theme and the input', async () => {
    ui.show(() => `${ui.useTheme().colorScheme} ${ui.useInput()}`, 'one');
    expect(ui.root()).toBe('dark one');
    ui.receive({ type: 'theme', theme: { colorScheme: 'light', vars: {} } });
    ui.receive({ type: 'input', input: 'two' });
    await ui.settle();
    expect(ui.root()).toBe('light two');
  });

  it('needs definePanel', () => {
    ui.receive({ type: 'init' });
    expect(ui.of('error')[0].message).toContain('definePanel');
  });
});

describe('host calls', () => {
  const lastCall = () => ui.of('call').at(-1)!;

  it('sends commands and returns their results', async () => {
    const read = ui.host.files.read('a.txt');
    expect(lastCall()).toMatchObject({ command: 'files.read', params: { path: 'a.txt', encoding: 'utf8' } });
    ui.receive({ type: 'result', id: lastCall().id, result: { content: 'A', size: 1 } });
    await expect(read).resolves.toEqual({ content: 'A', size: 1 });

    const get = ui.host.storage.get('k');
    ui.receive({ type: 'result', id: lastCall().id, result: { value: 3 } });
    await expect(get).resolves.toBe(3);

    const confirm = ui.host.confirm({ title: 'Delete?', confirmLabel: 'Delete', danger: true });
    expect(lastCall()).toMatchObject({ command: 'ui.confirm', params: { title: 'Delete?', text: '', confirm_label: 'Delete', danger: true } });
    ui.receive({ type: 'result', id: lastCall().id, result: { ok: true } });
    await expect(confirm).resolves.toBe(true);

    const refused = ui.host.clipboard.write('x');
    ui.receive({ type: 'result', id: lastCall().id, error: { code: 'permission_denied', message: 'no' } });
    await expect(refused).rejects.toMatchObject({ name: 'HostError', code: 'permission_denied', message: 'no' });
  });

  it('cancels a backend call', async () => {
    const controller = new AbortController();
    const query = ui.host.backend.call('db.query', { sql: 'select 1' }, { signal: controller.signal });
    const started = lastCall();
    expect(started.params).toEqual({ method: 'db.query', params: { sql: 'select 1' }, call_id: 'c1' });
    controller.abort();
    await expect(query).rejects.toMatchObject({ name: 'HostError', code: 'cancelled' });
    expect(lastCall()).toMatchObject({ command: 'backend.cancel', params: { call_id: 'c1' } });
    ui.receive({ type: 'result', id: started.id, error: { code: 'cancelled', message: '' } });

    await expect(ui.host.backend.call('db.query', null, { signal: AbortSignal.abort() })).rejects.toMatchObject({ name: 'HostError', code: 'cancelled' });
    expect(ui.of('call')).toHaveLength(2);
  });
});

describe('stack traces', () => {
  it('maps positions to the files of the plugin', () => {
    // Line 2, column 5 of the output is line 11, column 3 of b.ts.
    const map = new SourceMap({ sources: ['a.ts', 'b.ts'], mappings: 'AAAA;ICUE,CDVF' });
    expect(map.find(2, 5)).toEqual({ file: 'b.ts', line: 11, column: 3 });
    expect(map.find(2, 1)).toBeNull();
    expect(map.find(9, 1)).toBeNull();
    const locate = (url: string, line: number, column: number) => (url === 'blob:null/1' ? map.find(line, column) : null);
    for (const stack of ['Error: x\n    at App (blob:null/1:2:5)\n    at blob:null/other:2:5', 'App@blob:null/1:2:5\nblob:null/other:2:5']) {
      expect(mapStack(stack, locate)).toEqual({ stack: '  at App (b.ts:11:3)', first: { file: 'b.ts', line: 11, column: 3 } });
    }
  });
});
