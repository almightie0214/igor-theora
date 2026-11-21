import { useMemo, useRef, useState } from 'react';
import { t } from '../../app/language';
import { useConsoleData, useTaskLog } from '../../data';
import { SmallLabelButton } from '../../parts/controls';
import { Callout } from '../../parts/surfaces';
import type { DetailTabSlotProps } from '../detail/tabs';
import { LogExpansion } from './expansion';
import { PendingInputs } from './PendingInputs';
import { countItems, LogProjection } from './project';
import { LogResources } from './resources';
import { LogContext, RunSection } from './RunSection';
import type { EventBody, Run } from './types';
import { useContinuedRuns } from './useContinuedRuns';
import { useFollow } from './useFollow';
import { useRawLog } from './useRawLog';
import './log.css';

function useLogModel({ taskRef, task, selected, hostActive, documentVisible, address, raw }: DetailTabSlotProps) {
  const store = useConsoleData(), active = selected && hostActive && documentVisible;
  const structuredActive = active && !raw, addressKey = address.url.pathname + address.url.search;
  const stableRef = useMemo(() => ({ project: taskRef.project, goal: taskRef.goal, task: taskRef.task }), [taskRef.project, taskRef.goal, taskRef.task]);
  const log = useTaskLog(stableRef, structuredActive);
  const chain = useContinuedRuns(stableRef, log.runs as readonly Run[], structuredActive, addressKey);
  const rawLog = useRawLog(stableRef, active && raw, addressKey);
  const [projector] = useState(() => new LogProjection());
  const [cache] = useState(() => new LogResources<EventBody>()), [expansion] = useState(() => new LogExpansion());
  const runs = useMemo(() => projector.project(chain.runs), [projector, chain.runs]);
  const pending = useMemo(() => (task?.pending_inputs ?? []).filter(input => input.body !== undefined).sort((a, b) => a.id - b.id), [task?.pending_inputs]);
  const box = useRef<HTMLDivElement>(null), focusRun = raw ? 0 : Number(address.run) || 0;
  const content = useMemo(() => ({ runs, pending }), [runs, pending]);
  const count = raw ? rawLog.text?.split('\n').length ?? 0 : countItems(runs) + pending.length;
  const follow = useFollow(box, raw ? 'raw' : 'structured', active, count, raw ? rawLog.text : content, focusRun);
  const context = useMemo(() => ({ taskRef: stableRef, cache, expansion, active: structuredActive, address: addressKey, focusRun }),
    [stableRef, cache, expansion, structuredActive, addressKey, focusRun]);
  const retry = () => { if (log.error) store.logs.retry(stableRef); chain.retry(); };
  return { context, runs, pending, box, follow, rawLog, log, chain, retry };
}
function StructuredLog({ model }: { model: ReturnType<typeof useLogModel> }) {
  const { runs, pending, chain, log, context, box } = model;
  const loading = log.loading || chain.missing.length > 0 && !chain.error;
  return <>
    {loading && <p role="status">{t('불러오는 중…')}</p>}
    {!chain.missing.length && runs.map(run => <RunSection key={run.run} run={run} />)}
    <PendingInputs inputs={pending} expansion={context.expansion} box={box} />
    {!loading && !log.error && !chain.error && !runs.length && !pending.length && <p>{t('아직 로그가 없습니다.')}</p>}
  </>;
}
function LogTabContent(props: DetailTabSlotProps) {
  const model = useLogModel(props), { context, box, follow, rawLog, log, chain } = model;
  const error = props.raw ? rawLog.error : log.error?.message ?? chain.error;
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
