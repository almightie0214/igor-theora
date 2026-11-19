import type { ApiClient } from './api';
import type { ApiError } from './errors';
import type { Row, SourceSnapshot } from './types';

export type FinishedHeads = { rows?: readonly Row[]; summary: boolean; loading: boolean; error?: ApiError };
type Entry = { rev: string; value: FinishedHeads; request?: AbortController; pending?: Promise<void> };
export const emptyFinished: FinishedHeads = { summary: false, loading: false };

/** The rev, not tasks/tables notices, invalidates completed Goal headers. */
export class FinishedHeadsCache {
  private entries = new Map<string, Entry>();
  private listeners = new Set<() => void>();
  constructor(private api: ApiClient, private source: (project: string) => SourceSnapshot | undefined, private visible: () => boolean) {}
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };
  get = (project: string, summary = false): FinishedHeads => {
    const entry = this.entries.get(project);
    if (!entry || entry.rev !== this.source(project)?.finished?.rev) return emptyFinished;
    if (summary && !entry.value.summary && !entry.value.loading && !entry.value.error) return emptyFinished;
    return entry.value;
  };
  pause() {
    this.entries.forEach(entry => {
      entry.request?.abort();
      entry.request = undefined;
      entry.value = { ...entry.value, loading: false };
    });
    this.notify();
  }
  /** The signal owns this consumer's demand, not the shared transport. */
  async load(project: string, summary = false, signal?: AbortSignal): Promise<void> {
    if (signal?.aborted) return;
    const finished = this.source(project)?.finished;
    if (!this.visible() || !finished?.goals) return;
    const old = this.entries.get(project);
    if (old) {
      if (old.rev === finished.rev) {
        if (old.request) return this.waitForHeads(project, summary, old, signal);
        if (old.value.rows && (!summary || old.value.summary)) return;
      }
      old.request?.abort();
    }
    await this.readHeads(project, finished.rev, summary);
  }
  private async waitForHeads(project: string, summary: boolean, entry: Entry, signal?: AbortSignal) {
    await entry.pending;
    if (summary && !entry.value.summary && !entry.value.error) await this.load(project, true, signal);
  }
  private async readHeads(project: string, rev: string, summary: boolean) {
    const request = new AbortController();
    const entry: Entry = { rev, request, value: { ...this.get(project), loading: true, error: undefined } };
    this.entries.set(project, entry);
    const path = '/api/project-board?finished=1' + (summary ? '&summary=1' : '');
    entry.pending = this.api.get<{ goals: readonly Row[] }>(path, { project, signal: request.signal }).then(data => {
      if (!this.owns(project, entry, request)) return;
      entry.value = { rows: data.goals, summary, loading: false };
    }, error => {
      if (this.owns(project, entry, request)) entry.value = { summary, loading: false, error: error as ApiError };
    }).finally(() => {
      if (entry.request === request) entry.request = undefined;
      this.notify();
    });
    this.notify();
    await entry.pending;
  }
  private owns(project: string, entry: Entry, request: AbortController): boolean {
    return this.visible() && this.entries.get(project) === entry && entry.request === request
      && this.source(project)?.finished?.rev === entry.rev;
  }
  private notify() { this.listeners.forEach(listener => listener()); }
}
