export interface Boot {
  port: MessagePort;
  init: Record<string, any>;
}

export const bootKey = Symbol.for('conduit.boot');
