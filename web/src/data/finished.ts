import type { ApiClient } from './api';
import type { ApiError } from './errors';
import { RoundReader } from './reads';
import type { RoundState } from './reads';
import type { Row, SourceSnapshot } from './types';

export type FinishedHeads = {
  rows?: readonly Row[]; summary: boolean; loading: boolean; error?: ApiError; at?: string;
};
type Heads = { rev: string; summary: boolean; rows: readonly Row[] };
type View = { state?: RoundState<Heads>; value?: FinishedHeads };
type Entry = {
  project: string;
  reader: RoundReader<Heads>;
  retry: number;
  summaryDemands: Set<AbortSignal>;
  summaryOnce: boolean;
  summaryMode: boolean;
  reading?: { rev: string; summary: boolean };
  plain: View;
  summary: View;
};
const empty: FinishedHeads = { summary: false, loading: false };

/** Completed Goal headers per source, one shared RoundReader per project. Only `rev`
 * invalidates them: a change during a read finishes that read and runs one follow-up,
 * while `get` keeps the last response of the asked form. A `summary=1` response also
 * satisfies plain demands; a plain response follows up with `summary=1` only while a
 * summary demand still waits. */
export class FinishedHeadsCache {
  private entries = new Map<string, Entry>();
  private listeners = new Set<() => void>();
  constructor(private api: ApiClient, private source: (project: string) => SourceSnapshot | undefined, private visible: () => boolean) {}
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };
  get = (project: string, summary = false): FinishedHeads => this.view(project, summary);
  pause() { this.entries.forEach(entry => entry.reader.pause()); }

  /** The signal owns a summary consumer's demand, not the shared transport. */
  async load(project: string, summary = false, signal?: AbortSignal): Promise<void> {
    if (signal?.aborted) return;
    const finished = this.source(project)?.finished;
    if (!this.visible() || !finished?.goals) return;
    const entry = this.entry(project);
    if (summary) {
      if (signal) this.hold(entry, signal); else entry.summaryOnce = true;
    }
    const state = entry.reader.getSnapshot();
    if (!state.running && state.error) entry.retry++;
    this.sync(entry);
    await this.settled(entry, finished.rev, summary);
  }

  private hold(entry: Entry, signal: AbortSignal) {
    if (entry.summaryDemands.has(signal)) return;
    entry.summaryDemands.add(signal);
    signal.addEventListener('abort', () => {
      entry.summaryDemands.delete(signal);
      if (this.entries.get(entry.project) === entry && entry.reader.getSnapshot().running) this.sync(entry);
    }, { once: true });
  }
  private wantsSummary(entry: Entry) { return entry.summaryOnce || entry.summaryDemands.size > 0; }
  private nextSummaryMode(entry: Entry, rev: string): boolean {
    const state = entry.reader.getSnapshot(), want = this.wantsSummary(entry);
    if (state.running) return entry.reading && entry.reading.rev !== rev ? want : entry.summaryMode;
    if (want) return true;
    return Boolean(!state.error && state.data?.rev === rev && state.data.summary);
  }
  private sync(entry: Entry) {
    const finished = this.source(entry.project)?.finished, rev = finished?.rev ?? '';
    entry.summaryMode = this.nextSummaryMode(entry, rev);
    entry.reader.sync({
      target: entry.project,
      signal: JSON.stringify([rev, entry.summaryMode]),
      refresh: entry.retry,
      visible: this.visible() && Boolean(finished?.goals),
      run: signal => this.read(entry, signal),
    });
  }
  private async read(entry: Entry, signal: AbortSignal): Promise<Heads> {
    const rev = this.source(entry.project)?.finished?.rev ?? '', summary = this.wantsSummary(entry);
    if (summary) entry.summaryOnce = false;
    const reading = { rev, summary };
    entry.reading = reading;
    const path = '/api/project-board?finished=1' + (summary ? '&summary=1' : '');
    try {
      const data = await this.api.get<{ goals: readonly Row[] }>(path, { project: entry.project, signal });
      return { rev, summary, rows: data.goals };
    } finally {
      if (entry.reading === reading) entry.reading = undefined;
    }
  }
  private onReaderChange(entry: Entry) {
    const state = entry.reader.getSnapshot();
    const finished = this.source(entry.project)?.finished;
    if (!state.running && !state.error && this.visible() && finished?.goals
      && this.wantsSummary(entry) && !(state.data?.rev === finished.rev && state.data.summary)) {
      this.sync(entry);
      return;
    }
    this.notify();
  }
  private settled(entry: Entry, rev: string, summary: boolean): Promise<void> {
    const reader = entry.reader;
    const done = () => {
      const state = reader.getSnapshot();
      return !state.running || !state.error && state.data?.rev === rev && (!summary || state.data.summary);
    };
    if (done()) return Promise.resolve();
    return new Promise(resolve => {
      const stop = reader.subscribe(() => {
        if (!done()) return;
        stop();
        resolve();
      });
    });
  }
  private view(project: string, summary: boolean): FinishedHeads {
    if (!this.source(project)?.finished?.goals) return empty;
    const entry = this.entries.get(project);
    if (!entry) return empty;
    const state = entry.reader.getSnapshot(), slot = summary ? entry.summary : entry.plain;
    if (slot.state === state && slot.value) return slot.value;
    slot.state = state;
    slot.value = toHeads(state, summary);
    return slot.value;
  }
  private entry(project: string): Entry {
    const existing = this.entries.get(project);
    if (existing) return existing;
    const reader = new RoundReader<Heads>();
    const entry: Entry = {
      project, reader, retry: 0, summaryDemands: new Set(),
      summaryOnce: false, summaryMode: false, plain: {}, summary: {},
    };
    reader.subscribe(() => this.onReaderChange(entry));
    this.entries.set(project, entry);
    return entry;
  }
  private notify() { this.listeners.forEach(listener => listener()); }
}

function toHeads(state: RoundState<Heads>, summary: boolean): FinishedHeads {
  const error = state.error as ApiError | undefined;
  const data = state.data && (!summary || state.data.summary) ? state.data : undefined;
  if (!data) return state.running || error ? { summary: false, loading: state.running, error } : empty;
  return {
    rows: data.rows, summary: data.summary, loading: state.running, error,
    at: state.updatedAt ? new Date(state.updatedAt).toISOString() : undefined,
  };
}
