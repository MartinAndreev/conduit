import type { FromWorker, ToWorker } from './protocol';
import { InvalidGrammarError, LineTokenizer, loadGrammar, SlowGrammarError } from './tokenizer';

const SLICE_MS = 8;

const scope = self as unknown as {
  onmessage: ((event: MessageEvent<ToWorker>) => void) | null;
  postMessage: (message: FromWorker, transfer?: Transferable[]) => void;
  close: () => void;
};

let tokenizer: LineTokenizer | null = null;
let version = 0;
let wanted = 0;
let running = false;

// Between two slices the edits that have come in the meantime are taken first.
const slices = new MessageChannel();
slices.port1.onmessage = () => guard(slice);

function slice() {
  const run = tokenizer?.step(wanted, SLICE_MS);
  if (!run) {
    running = false;
    scope.postMessage({ type: 'idle', version });
    return;
  }
  const tokens = Uint32Array.from(run.tokens);
  scope.postMessage({ type: 'tokens', version, from: run.from, tokens }, [tokens.buffer]);
  slices.port2.postMessage(null);
}

function receive(message: ToWorker) {
  switch (message.type) {
    case 'open':
      tokenizer = new LineTokenizer(loadGrammar(message.grammar), message.lines);
      scope.postMessage({ type: 'ready' });
      return;
    case 'update':
      message.edits.forEach((edit) => tokenizer?.edit(edit));
      version = message.version;
      wanted = message.to;
      if (running) return;
      running = true;
      slices.port2.postMessage(null);
  }
}

function stop(error: unknown) {
  const problem =
    error instanceof InvalidGrammarError ? 'invalid' : error instanceof SlowGrammarError ? 'too_slow' : 'failed';
  scope.postMessage({ type: 'problem', problem });
  scope.close();
}

function guard(work: () => void) {
  try {
    work();
  } catch (error) {
    stop(error);
  }
}

scope.onmessage = (event) => guard(() => receive(event.data));
