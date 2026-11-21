import { reconcile } from '../../data/merge';
import { eventBatch } from './eventCursor';
import type { EventCursor } from './eventCursor';
import { accumulator, applyEvent, flush } from './project-events';
import type { Accumulator } from './project-events';
import type { Item, Run, RunView } from './types';

type Entry = { acc: Accumulator; cursor: EventCursor; view: RunView };
function sameList<T>(left: readonly T[], right: readonly T[]) { return left.length === right.length && left.every((item, i) => item === right[i]); }
function sameRun(old: RunView, candidate: RunView) {
  return old.header === candidate.header && old.model === candidate.model && old.effort === candidate.effort &&
    old.open === candidate.open && old.items === candidate.items && old.gates === candidate.gates;
}
function shareRebuiltItems(previous: readonly Item[], next: readonly Item[]) {
  const byKey = new Map(previous.map(item => [item.key, item]));
  return next.map(item => reconcile(byKey.get(item.key), item));
}
function updateItems(previous: Entry | undefined, run: Run) {
  const batch = eventBatch(previous?.cursor, run.events);
  const acc = previous && !batch.reset ? previous.acc : accumulator();
  const revision = acc.revision;
  batch.added.forEach(event => applyEvent(acc, event));
  if (!run.open) flush(acc);
  let items: readonly Item[] = previous?.view.items ?? [];
  if (batch.reset || acc.revision !== revision) {
    items = [...acc.items.values()];
    if (previous && batch.reset) items = shareRebuiltItems(previous.view.items, items);
    if (previous && sameList(items, previous.view.items)) items = previous.view.items;
  }
  return { acc, cursor: batch.cursor, items };
}
/** Each run owns the event cursor, model timing, pending call queues and commentary
 * fold state. Normal SSE updates process only the appended suffix. Only a gap
 * insertion/replacement rebuilds historical events and reconciles rows by key. */
export class LogProjection {
  private sources = new WeakMap<Run, RunView>();
  private entries = new Map<number, Entry>();
  private last: readonly RunView[] = [];
  project(runs: readonly Run[]) {
    const next = runs.map(run => this.projectRun(run));
    if (!sameList(next, this.last)) this.last = next;
    return this.last;
  }
  private projectRun(run: Run): RunView {
    const cached = this.sources.get(run);
    if (cached) return cached;
    const previous = this.entries.get(run.run), old = previous?.view;
    const { acc, cursor, items } = updateItems(previous, run);
    let gates: readonly RunView[] = (run.gates ?? []).map(gate => this.projectRun(gate));
    if (old && sameList(gates, old.gates)) gates = old.gates;
    const candidate = { run: run.run, header: run.header ?? `run ${run.run}`, model: run.model ?? '', effort: acc.effort,
      open: Boolean(run.open), items, gates };
    const view = old && sameRun(old, candidate) ? old : candidate;
    this.sources.set(run, view); this.entries.set(run.run, { acc, cursor, view });
    return view;
  }
}
export function countItems(runs: readonly RunView[]): number {
  return runs.reduce((count, run) => count + run.items.length + countItems(run.gates), 0);
}
