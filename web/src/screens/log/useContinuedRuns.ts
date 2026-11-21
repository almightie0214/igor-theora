import { useEffect, useState, useSyncExternalStore } from 'react';
import { t } from '../../app/language';
import { useApi } from '../../data';
import type { TaskRef } from '../../data';
import { ContinuationIndex } from './continuation';
import { LogResources } from './resources';
import type { Run } from './types';

export const logPath = (ref: TaskRef) => `/api/log/${encodeURIComponent(ref.goal)}/${encodeURIComponent(ref.task)}`;
function collect(runs: readonly Run[], ref: TaskRef, cache: LogResources<readonly Run[]>, links: ContinuationIndex) {
  const base = new Map(runs.map(run => [run.run, run]));
  const emitted = new Set<number>(), visiting = new Set<number>();
  const ordered: Run[] = [], missing = new Set<number>();
  let error: string | undefined;
  const visit = (run: Run) => {
    if (visiting.has(run.run) || emitted.has(run.run)) return;
    visiting.add(run.run);
    const from = links.from(run);
    if (from && !visiting.has(from)) {
      const path = `${logPath(ref)}?run=${from}`, state = cache.get(JSON.stringify([ref.project, path]));
      const ancestor = base.get(from) ?? state.data?.find(item => item.run === from);
      if (ancestor) visit(ancestor);
      else { missing.add(from); error ??= state.error ?? (state.data ? t('대상을 찾을 수 없습니다.') : undefined); }
    }
    visiting.delete(run.run); emitted.add(run.run); ordered.push(run);
  };
  runs.forEach(visit);
  return { runs: ordered, missing: [...missing], error };
}
export function useContinuedRuns(ref: TaskRef, runs: readonly Run[], active: boolean, address: string) {
  const api = useApi(), [cache] = useState(() => new LogResources<readonly Run[]>());
  const [retry, setRetry] = useState(0), [links] = useState(() => new ContinuationIndex());
  useSyncExternalStore(cache.subscribe, cache.getVersion, cache.getVersion);
  const chain = collect(runs, ref, cache, links), missing = chain.missing.join(',');
  const { project, goal, task } = ref;
  useEffect(() => {
    if (!active || !missing) return;
    const releases = missing.split(',').map(id => cache.retain(api, project, `${logPath({ project, goal, task })}?run=${id}`, address));
    return () => releases.forEach(release => release?.());
  }, [api, cache, project, goal, task, missing, active, address, retry]);
  return { ...chain, retry: () => {
    chain.missing.forEach(id => cache.invalidate(JSON.stringify([project, `${logPath(ref)}?run=${id}`])));
    setRetry(value => value + 1);
  } };
}
