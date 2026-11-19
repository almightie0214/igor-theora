import type { LogRun, Row, RowsMessage, SourceSnapshot } from './types';

/** Preserve references to equal JSON subtrees, including unchanged rows in a fresh base. */
export function reconcile<T>(before: T | undefined, next: T): T {
  if (Object.is(before, next)) return next;
  if (!before || !next || typeof before !== 'object' || typeof next !== 'object') return next;
  if (Array.isArray(before) && Array.isArray(next)) {
    const result = next.map((value, index) => reconcile(before[index], value));
    return (before.length === result.length && result.every((value, index) => value === before[index]) ? before : result) as T;
  }
  if (Array.isArray(before) || Array.isArray(next)) return next;
  const old = before as Record<string, unknown>, values = next as Record<string, unknown>;
  const result = Object.fromEntries(Object.keys(values).map(key => [key, reconcile(old[key], values[key])]));
  return (Object.keys(old).length === Object.keys(result).length && Object.keys(result).every(key => old[key] === result[key]) ? before : result) as T;
}

const rowKey = (row: Row) => JSON.stringify([row.goal ?? '', row.id]);
export function mergeRows(before: readonly Row[] = [], changed: readonly Row[] = [], removed: readonly Row[] = []): readonly Row[] {
  const rows = new Map(before.map(row => [rowKey(row), row]));
  removed.forEach(row => rows.delete(rowKey(row)));
  changed.forEach(row => rows.set(rowKey(row), reconcile(rows.get(rowKey(row)), row)));
  const result = [...rows.values()].sort((a, b) => (a.seq ?? 0) - (b.seq ?? 0));
  return before.length === result.length && result.every((row, index) => row === before[index]) ? before : result;
}

export function mergeSnapshot(before: SourceSnapshot, message: RowsMessage): SourceSnapshot {
  const { source, removed, ...changes } = message;
  void source;
  const next = { ...before };
  for (const key of Object.keys(changes)) {
    if (!['tasks', 'goals', 'graph_tasks'].includes(key)) next[key] = reconcile(before[key], changes[key]);
  }
  for (const key of ['tasks', 'goals', 'graph_tasks'] as const) {
    if (key in changes || removed?.[key]) next[key] = mergeRows(before[key] ?? [], changes[key] ?? [], removed?.[key]);
  }
  return Object.keys(next).every(key => next[key] === before[key]) ? before : next;
}

export function mergeLogRuns(before: readonly LogRun[], changed: readonly LogRun[]): readonly LogRun[] {
  const runs = new Map(before.map(run => [run.run, run]));
  for (const run of changed) {
    const old = runs.get(run.run);
    const events = new Map(old?.events.map(event => [event.seq, event]));
    run.events.forEach(event => events.set(event.seq, event));
    // A completed run cannot reopen. A gap response may be newer than buffered live headers.
    const header = old?.open === false && run.open === true ? old : run;
    runs.set(run.run, { ...old, ...header, events: [...events.values()].sort((a, b) => a.seq - b.seq),
      gates: mergeLogRuns(old?.gates ?? [], run.gates ?? []) });
  }
  return reconcile(before, [...runs.values()].sort((a, b) => a.run - b.run));
}

export function logCursor(runs: readonly LogRun[]): number {
  return runs.reduce((after, run) => Math.max(after, run.events.reduce((seq, event) => Math.max(seq, event.seq), 0), logCursor(run.gates ?? [])), 0);
}
