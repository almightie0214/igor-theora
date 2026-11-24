import { useMemo, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { t } from '../../app/language';
import { useConsoleData, useTaskLog } from '../../data';
import type { TaskRef } from '../../data';
import { SmallLabelButton } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import { runMeta } from '../../shell/names';
import type { DetailTabSlotProps } from '../detail/tabs';
import { LogExpansion } from './expansion';
import { PendingInputs } from './PendingInputs';
import { countItems, LogProjection } from './project';
import { LogResources, useLogResource } from './resources';
import { LogContext, RunSection } from './RunSection';
import type { EventBody, Run } from './types';
import { logPath, useContinuedRuns } from './useContinuedRuns';
import type { ChainEntry } from './useContinuedRuns';
import { useFollow } from './useFollow';
import { useRawLog } from './useRawLog';
import './log.css';

function useLogModel({ taskRef, task, selected, hostActive, documentVisible, address, raw }: DetailTabSlotProps) {
  const store = useConsoleData(), active = selected && hostActive && documentVisible;
  const structuredActive = active && !raw, addressKey = address.url.pathname + address.url.search;
  const stableRef = useMemo(() => ({ project: taskRef.project, goal: taskRef.goal, task: taskRef.task }), [taskRef.project, taskRef.goal, taskRef.task]);
  const log = useTaskLog(stableRef, structuredActive);
  const chain = useContinuedRuns(stableRef, log.runs as readonly Run[]);
  const rawLog = useRawLog(stableRef, active && raw, addressKey);
  const [projector] = useState(() => new LogProjection());
  const [cache] = useState(() => new LogResources<EventBody>()), [expansion] = useState(() => new LogExpansion());
  const runs = useMemo(() => projector.project(chain.runs), [projector, chain.runs]);
  const attempts = useMemo(() => new Map(task?.runs?.map(row => [row.id, row.attempt]) ?? []), [task?.runs]);
  const pending = useMemo(() => (task?.pending_inputs ?? []).filter(input => input.body !== undefined).sort((a, b) => a.id - b.id), [task?.pending_inputs]);
  const box = useRef<HTMLDivElement>(null), focusRun = raw ? 0 : Number(address.run) || 0;
  const content = useMemo(() => ({ runs, pending }), [runs, pending]);
  const count = raw ? rawLog.text?.split('\n').length ?? 0 : countItems(runs) + pending.length;
  const follow = useFollow(box, raw ? 'raw' : 'structured', active, count, raw ? rawLog.text : content, focusRun);
  const context = useMemo(() => ({ taskRef: stableRef, cache, expansion, active: structuredActive, address: addressKey, focusRun }),
    [stableRef, cache, expansion, structuredActive, addressKey, focusRun]);
  const retry = () => store.logs.retry(stableRef);
  return { context, runs, attempts, pending, box, follow, rawLog, log, chain, retry };
}
function MissingRunSection({ run, cache, taskRef, active, address }: {
  run: number; cache: LogResources<readonly Run[]>; taskRef: TaskRef; active: boolean; address: string;
}) {
  const read = useLogResource(cache, taskRef.project, `${logPath(taskRef)}?run=${run}`, active, address);
  const error = read.error ?? (read.data ? t('대상을 찾을 수 없습니다.') : undefined);
  const loading = read.loading || (!error && !read.data && active && read.cancelledAt !== address);
  return <section className="task-log-run task-log-missing">
    {loading && <p role="status">{t('불러오는 중…')}</p>}
    {error && <Callout kind="error">{t('로그를 불러오지 못했습니다: ')}{error}{' '}
      <SmallLabelButton onPress={read.retry}>{t('다시 시도')}</SmallLabelButton></Callout>}
  </section>;
}
function entryId(entry: ChainEntry) {
  return entry.kind === 'run' ? entry.run.run : entry.run;
}
function entryAttempt(entry: ChainEntry, attempts: ReadonlyMap<number, number>) {
  return attempts.get(entryId(entry)) || (entry.kind === 'run' ? runMeta(entry.run.header ?? '').attempt : 0);
}
function logEntries(model: ReturnType<typeof useLogModel>): ReactNode[] {
  const { runs, attempts, chain, context } = model;
  const views = new Map(runs.map(view => [view.run, view]));
  const nodes: ReactNode[] = [];
  let previousAttempt = 0;
  for (const entry of chain.entries) {
    const id = entryId(entry), attempt = entryAttempt(entry, attempts);
    if (attempt > 0 && previousAttempt > 0 && attempt !== previousAttempt) {
      const label = t('시도 {0}', attempt);
      nodes.push(<div key={`attempt:${id}:${attempt}`} className="task-log-attempt" role="separator" aria-label={label}>{label}</div>);
    }
    if (attempt > 0) previousAttempt = attempt;
    const view = entry.kind === 'run' ? views.get(id) : undefined;
    nodes.push(view ? <RunSection key={view.run} run={view} />
      : <MissingRunSection key={`missing:${id}`} run={id} cache={chain.cache}
          taskRef={context.taskRef} active={context.active} address={context.address} />);
  }
  return nodes;
}
function StructuredLog({ model }: { model: ReturnType<typeof useLogModel> }) {
  const { pending, chain, log, context, box } = model;
  return <>
    {log.loading && <p role="status">{t('불러오는 중…')}</p>}
    {logEntries(model)}
    <PendingInputs inputs={pending} expansion={context.expansion} box={box} />
    {!log.loading && !log.error && !chain.entries.length && !pending.length && <p>{t('아직 로그가 없습니다.')}</p>}
  </>;
}
function LogTabContent(props: DetailTabSlotProps) {
  const model = useLogModel(props), { context, box, follow, rawLog, log } = model;
  const error = props.raw ? rawLog.error : log.error?.message;
  return <LogContext value={context}><div className="task-log-pane">
    {error && <Callout kind="error">{t('로그를 불러오지 못했습니다: ')}{error}{' '}
      <SmallLabelButton onPress={props.raw ? rawLog.retry : model.retry}>{t('다시 시도')}</SmallLabelButton></Callout>}
    <div ref={box} className="task-log-scroll" role="region" aria-label={t('로그')} tabIndex={-1} onScroll={follow.onScroll}>
      {props.raw ? <>{rawLog.loading && <p role="status">{t('불러오는 중…')}</p>}<pre className="task-log-raw" data-user>{rawLog.text}</pre></>
        : <StructuredLog model={model} />}
    </div>
    {follow.unread > 0 && <SmallLabelButton className="task-log-new" icon="down" onPress={follow.jump}>{t('새 로그 {0}개', follow.unread)}</SmallLabelButton>}
  </div></LogContext>;
}
export function TaskLogTab(props: DetailTabSlotProps) {
  return <LogTabContent key={JSON.stringify(props.taskRef)} {...props} />;
}
