import { useState, useSyncExternalStore } from 'react';
import type { TaskRef } from '../../data';
import { ContinuationIndex } from './continuation';
import { LogResources } from './resources';
import type { Run } from './types';

export type ChainEntry = { kind: 'run'; run: Run } | { kind: 'missing'; run: number };

export const logPath = (ref: TaskRef) => `/api/log/${encodeURIComponent(ref.goal)}/${encodeURIComponent(ref.task)}`;
function collect(runs: readonly Run[], ref: TaskRef, cache: LogResources<readonly Run[]>, links: ContinuationIndex) {
  const base = new Map(runs.map(run => [run.run, run]));
  const emitted = new Set<number>(), visiting = new Set<number>();
  const entries: ChainEntry[] = [], ordered: Run[] = [];
  const visit = (run: Run) => {
    if (visiting.has(run.run) || emitted.has(run.run)) return;
    visiting.add(run.run);
    const from = links.from(run);
    if (from && !visiting.has(from) && !emitted.has(from)) {
      const path = `${logPath(ref)}?run=${from}`, state = cache.get(JSON.stringify([ref.project, path]));
      const ancestor = base.get(from) ?? state.data?.find(item => item.run === from);
      if (ancestor) visit(ancestor);
      else { emitted.add(from); entries.push({ kind: 'missing', run: from }); }
    }
    visiting.delete(run.run); emitted.add(run.run);
    ordered.push(run); entries.push({ kind: 'run', run });
  };
  runs.forEach(visit);
  return { entries, runs: ordered, cache };
}
export function useContinuedRuns(ref: TaskRef, runs: readonly Run[]) {
  const [cache] = useState(() => new LogResources<readonly Run[]>());
  const [links] = useState(() => new ContinuationIndex());
  useSyncExternalStore(cache.subscribe, cache.getVersion, cache.getVersion);
  return collect(runs, ref, cache, links);
}
