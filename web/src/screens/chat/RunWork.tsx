import { useEffect, useMemo, useRef, useSyncExternalStore } from 'react';
import { t } from '../../app/language';
import { useConsoleData } from '../../data';
import type { ApiError, ConsoleStore, LogRun } from '../../data';
import type { TaskLog } from '../../data/logs';
import { Icon, SmallLabelButton } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { WorkEvents } from './WorkEvents';

const designerRef = (project: string, run?: number) => ({ project, goal: 'theora-designer', task: 'designer', run });
export function validRun(value: unknown): value is number { return Number.isSafeInteger(value) && Number(value) > 0; }
export function continuedFrom(run: LogRun, seen: readonly number[]) {
  const from = Number(run.events.find(event => event.kind === 'note' && event.label === 'continued_from')?.text);
  return validRun(from) && !seen.includes(from) ? from : undefined;
}
export type WorkChain = {
  runs: readonly LogRun[]; loading: boolean; error: ApiError | null; missing: boolean; retry: () => void;
};
type ChainState = {
  runs: readonly LogRun[]; ancestors: readonly number[]; loading: boolean; error: ApiError | null;
  missing: boolean; failed: readonly (number | undefined)[];
};
function collectChain(store: ConsoleStore, log: TaskLog, project: string, rootRun?: number): ChainState {
  const seen: number[] = rootRun === undefined ? [] : [rootRun];
  const ancestors: number[] = [], runs: LogRun[] = [];
  const failed: (number | undefined)[] = log.error ? [rootRun] : [];
  let loading = log.loading, error = log.error, missing = false;
  const visit = (current: TaskLog) => {
    for (const run of current.runs) {
      const from = continuedFrom(run, seen);
      if (from !== undefined) {
        seen.push(from); ancestors.push(from);
        const earlier = store.logs.get(designerRef(project, from));
        if (earlier.error) { error ??= earlier.error; failed.push(from); if (!earlier.runs.length) { missing = true; continue; } }
        else if (!earlier.runs.length) { loading = true; missing = true; continue; }
        visit(earlier);
      }
      runs.push(run);
    }
  };
  visit(log);
  return { runs, ancestors, loading, error, missing, failed };
}
function sameRuns(left: readonly LogRun[], right: readonly LogRun[]) {
  return left.length === right.length && left.every((item, index) => item === right[index]);
}
class ChainTracker {
  private version = 0;
  private last: readonly LogRun[] = [];
  constructor(private store: ConsoleStore) {}
  subscribe = (listener: () => void) => this.store.logs.subscribe(() => { this.version++; listener(); });
  get = () => this.version;
  share(runs: readonly LogRun[]) {
    if (!sameRuns(this.last, runs)) this.last = runs;
    return this.last;
  }
}
/** Each linked run owns its own cursor. Continuation edges never broaden a GET to the Task. */
export function useWorkChain(log: TaskLog, project: string, active: boolean, rootRun?: number): WorkChain {
  const store = useConsoleData();
  const tracker = useMemo(() => new ChainTracker(store), [store]);
  const version = useSyncExternalStore(tracker.subscribe, tracker.get, tracker.get);
  const chain = useMemo(() => {
    void version;
    const next = collectChain(store, log, project, rootRun);
    return { ...next, runs: tracker.share(next.runs) };
  }, [store, log, project, rootRun, version, tracker]);
  const retained = useRef(new Map<string, () => void>());
  const wantedKey = active ? chain.ancestors.map(id => `${project}:${id}`).join(',') : '';
  useEffect(() => {
    const map = retained.current;
    const wanted = new Set(wantedKey ? wantedKey.split(',') : []);
    map.forEach((release, key) => { if (!wanted.has(key)) { release(); map.delete(key); } });
    wanted.forEach(key => {
      if (map.has(key)) return;
      const run = Number(key.slice(key.lastIndexOf(':') + 1));
      map.set(key, store.logs.retain(designerRef(project, run)));
    });
  }, [store, project, wantedKey]);
  useEffect(() => {
    const map = retained.current;
    return () => { map.forEach(release => release()); map.clear(); };
  }, [store]);
  const retry = () => { chain.failed.forEach(id => store.logs.retry(designerRef(project, id))); };
  return { runs: chain.runs, loading: chain.loading, error: chain.error, missing: chain.missing, retry };
}
export function RunWork({ chain, project, active }: { chain: WorkChain; project: string; active: boolean }) {
  return <>
    {chain.loading && !chain.error && <p role="status">{t('불러오는 중…')}</p>}
    {chain.error && <Callout kind="error">{t('로그를 불러오지 못했습니다: ')}{chain.error.message}
      <SmallLabelButton isDisabled={!active} onPress={chain.retry}>{t('다시 시도')}</SmallLabelButton>
    </Callout>}
    {!chain.missing && chain.runs.map(run => <section key={run.run} data-run={run.run}>
      <h3 data-user>{String(run.header ?? `run ${run.run}`)}</h3>
      <WorkEvents project={project} events={run.events} active={active} />
      {run.open === true && <div className="chat-work-waiting"><Icon name="spinner" className="chat-working" />{t('다음 이벤트 대기 중')}</div>}
    </section>)}
  </>;
}
