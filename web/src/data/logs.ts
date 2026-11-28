import type { ApiClient } from './api';
import { ApiError } from './errors';
import { logCursor, mergeLogRuns } from './merge';
import { logKey, logTargetKey } from './types';
import type { LogMessage, LogRun, LogRef } from './types';

export type TaskLog = { runs: readonly LogRun[]; after: number; loading: boolean; error: ApiError | null };
type Entry = {
  ref: LogRef; users: number; value: TaskLog; gap: boolean;
  request?: AbortController; buffered: readonly LogRun[];
};
export const emptyLog: TaskLog = { runs: [], after: 0, loading: false, error: null };

/** Only visible consumers retain a log. Source base.after is never a consumed Task cursor.
 * A gap read freezes after until it succeeds; live runs are buffered and deduplicated by
 * run/event seq after that read. Failure/abort must leave the gap and its cursor intact.
 */
export class LogStore {
  private entries = new Map<string, Entry>();
  private ready = new Set<string>();
  private listeners = new Set<() => void>();
  constructor(private api: ApiClient) {}
  subscribe = (listener: () => void) => { this.listeners.add(listener); return () => { this.listeners.delete(listener); }; };
  get = (ref: LogRef): TaskLog => this.entries.get(logKey(ref))?.value ?? emptyLog;
  retain(ref: LogRef): () => void {
    const key = logKey(ref);
    let entry = this.entries.get(key);
    if (!entry) {
      entry = { ref, users: 0, value: emptyLog, gap: true, buffered: [] };
      this.entries.set(key, entry);
    }
    entry.users++;
    this.sync(entry);
    return () => {
      if (--entry.users !== 0) return;
      this.cancel(entry);
      // Keep the consumed cursor and rows for reopening, but fetch the intervening gap.
      entry.gap = true;
    };
  }
  pause() {
    this.ready.clear();
    this.entries.forEach(entry => { this.cancel(entry); entry.gap = true; });
  }
  disconnect(projects: readonly string[]) {
    projects.forEach(project => this.ready.delete(project));
    this.entries.forEach(entry => {
      if (!projects.includes(entry.ref.project)) return;
      this.cancel(entry);
      entry.gap = true;
    });
  }
  base(project: string) {
    this.ready.add(project);
    this.entries.forEach(entry => {
      if (entry.ref.project !== project) return;
      this.cancel(entry);
      entry.gap = true;
      this.sync(entry);
    });
  }
  push(message: LogMessage) {
    if (!this.ready.has(message.project)) return;
    this.entries.forEach(entry => {
      if (!entry.users || logTargetKey(entry.ref) !== logTargetKey(message)) return;
      const runs = this.selectRuns(entry, message.runs);
      if (!runs.length) return;
      if (entry.gap) { entry.buffered = mergeLogRuns(entry.buffered, runs); return; }
      this.publish(entry, { ...entry.value, runs: mergeLogRuns(entry.value.runs, runs),
        after: Math.max(entry.value.after, logCursor(runs)) });
    });
  }
  retry(ref: LogRef) { const entry = this.entries.get(logKey(ref)); if (entry) this.sync(entry); }
  private selectRuns(entry: Entry, runs: readonly LogRun[]) {
    return entry.ref.run === undefined ? runs : runs.filter(run => run.run === entry.ref.run);
  }
  private cancel(entry: Entry) {
    const request = entry.request;
    entry.request = undefined;
    request?.abort();
    if (entry.value.loading) this.publish(entry, { ...entry.value, loading: false });
  }
  private sync(entry: Entry) {
    if (!entry.users || !entry.gap || entry.request || !this.ready.has(entry.ref.project)) return;
    const request = new AbortController();
    entry.request = request;
    // Anything buffered before this read is covered by its unchanged starting cursor.
    entry.buffered = [];
    this.publish(entry, { ...entry.value, loading: true, error: null });
    const { ref } = entry;
    const path = ref.design
      ? `/api/design/log?run=${ref.run}&after=${entry.value.after}`
      : `/api/log/${encodeURIComponent(ref.goal)}/${encodeURIComponent(ref.task)}?after=${entry.value.after}${ref.run === undefined ? '' : `&run=${ref.run}`}`;
    void this.api.get<readonly LogRun[]>(path, { project: ref.project, signal: request.signal }).then(runs => {
      if (entry.request !== request) return;
      const merged = mergeLogRuns(mergeLogRuns(entry.value.runs, this.selectRuns(entry, runs)), entry.buffered);
      entry.buffered = [];
      entry.gap = false;
      entry.request = undefined;
      this.publish(entry, { runs: merged, after: Math.max(entry.value.after, logCursor(merged)), loading: false, error: null });
    }, error => {
      if (entry.request !== request) return;
      entry.request = undefined;
      this.publish(entry, { ...entry.value, loading: false, error: error as ApiError });
    });
  }
  private publish(entry: Entry, value: TaskLog) { entry.value = value; this.listeners.forEach(listener => listener()); }
}
