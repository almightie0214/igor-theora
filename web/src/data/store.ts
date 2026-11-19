import { ApiClient } from './api';
import { LogStore } from './logs';
import { FinishedHeadsCache } from './finished';
import { mergeSnapshot, reconcile } from './merge';
import type { BaseMessage, EngineState, LogMessage, RowsMessage, SourceSnapshot, TablesMessage } from './types';

export type SourceSignal = { base: number; tables: Readonly<Record<string, number>> };
export type ConsoleState = {
  readonly currentProject: string;
  readonly sources: Readonly<Record<string, SourceSnapshot>>;
  /** Server snapshot cursors, not consumed log cursors. */
  readonly cursors: Readonly<Record<string, number>>;
  readonly signals: Readonly<Record<string, SourceSignal>>;
  readonly visible: boolean;
  readonly uiRestart: number;
};
export const emptySignal: SourceSignal = { base: 0, tables: {} };

export class ConsoleStore {
  private state: ConsoleState = { currentProject: '', sources: {}, cursors: {}, signals: {}, visible: false, uiRestart: 0 };
  private listeners = new Set<() => void>();
  readonly logs: LogStore;
  readonly finished: FinishedHeadsCache;
  constructor(readonly api = new ApiClient()) {
    this.logs = new LogStore(api);
    this.finished = new FinishedHeadsCache(api, project => this.state.sources[project], () => this.state.visible);
  }
  getSnapshot = () => this.state;
  select<T>(select: (state: ConsoleState) => T): () => T {
    let snapshot: ConsoleState | undefined;
    let value: T;
    return () => {
      if (snapshot !== this.state) { value = reconcile(value, select(this.state)); snapshot = this.state; }
      return value;
    };
  }
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };
  setVisible(visible: boolean) {
    if (visible === this.state.visible) return;
    this.state = { ...this.state, visible };
    if (!visible) { this.logs.pause(); this.finished.pause(); }
    this.publish(this.state);
  }
  base(message: BaseMessage) {
    const sources = { ...this.state.sources }, cursors = { ...this.state.cursors }, signals = { ...this.state.signals };
    let currentProject = this.state.currentProject;
    for (const item of message.sources) {
      sources[item.project] = reconcile(sources[item.project], item.snapshot);
      cursors[item.project] = item.after;
      const signal = signals[item.project] ?? emptySignal;
      signals[item.project] = { ...signal, base: signal.base + 1 };
      if (item.current) currentProject = item.project;
    }
    this.publish({ ...this.state, sources, cursors, signals, currentProject });
    if (this.state.visible) message.sources.forEach(item => this.logs.base(item.project));
  }
  rows(message: RowsMessage) {
    const old = this.state.sources[message.source];
    if (!old) return;
    const next = mergeSnapshot(old, message);
    if (old === next) return;
    this.publish({ ...this.state, sources: { ...this.state.sources, [message.source]: next } });
  }
  log(message: LogMessage) { this.logs.push(message); }
  tables(message: TablesMessage) {
    const signal = this.state.signals[message.project] ?? emptySignal;
    const tables = { ...signal.tables };
    message.tables.forEach(name => { tables[name] = (tables[name] ?? 0) + 1; });
    this.publish({ ...this.state, signals: { ...this.state.signals, [message.project]: { ...signal, tables } } });
  }
  uiRestart() { this.publish({ ...this.state, uiRestart: this.state.uiRestart + 1 }); }
  private publish(state: ConsoleState) { this.state = state; this.listeners.forEach(listener => listener()); }
}

/** Home engine state is independent of a board filter or a foreign detail source. */
export function homeEngine(state: ConsoleState): EngineState | undefined {
  return state.sources[state.currentProject]?.engine;
}

/** For a visible panel: changes in a relevant table or any new base require a read.
 * Consumers keep their own dirty/read generation when hidden or unmounted. */
export function panelRevision(state: ConsoleState, project: string, tables: readonly string[]): string {
  const signal = state.signals[project] ?? emptySignal;
  return JSON.stringify([signal.base, ...tables.map(name => signal.tables[name] ?? 0)]);
}
