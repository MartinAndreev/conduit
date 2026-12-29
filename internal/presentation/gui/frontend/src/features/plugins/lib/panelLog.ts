import { MAX_TEXT, type LogLevel } from '../model/panelMessages';

export interface PanelLogEntry {
  id: number;
  level: LogLevel;
  text: string;
  at: number;
}

const MAX_ENTRIES = 300;

/** The developer log of one panel. Kept outside of React, so that a noisy panel redraws only the open log. */
export class PanelLog {
  private entries: PanelLogEntry[] = [];
  private nextId = 1;
  private readonly listeners = new Set<() => void>();
  private readonly warned = new Set<string>();

  add(level: LogLevel, text: string) {
    const entry = { id: this.nextId++, level, text: text.slice(0, MAX_TEXT), at: Date.now() };
    this.entries = [...this.entries.slice(1 - MAX_ENTRIES), entry];
    this.listeners.forEach((listener) => listener());
  }

  /** For what comes again with each redraw: the same text is written once. */
  warnOnce(text: string) {
    if (this.warned.has(text) || this.warned.size >= MAX_ENTRIES) return;
    this.warned.add(text);
    this.add('warn', text);
  }

  clear() {
    this.entries = [];
    this.warned.clear();
    this.listeners.forEach((listener) => listener());
  }

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
    };
  };

  snapshot = () => this.entries;
}
