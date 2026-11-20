import { t } from '../../app/language';
import { useConsoleData, useTaskLog } from '../../data';
import { SmallLabelButton } from '../../parts/controls';
import type { LogRun } from '../../data';
import type { TaskLog } from '../../data/logs';
import { Callout } from '../../parts/surfaces';
import { WorkEvents } from './WorkEvents';

export function validRun(value: unknown): value is number { return Number.isSafeInteger(value) && Number(value) > 0; }
export function continuedFrom(run: LogRun, seen: readonly number[]) {
  const from = Number(run.events.find(event => event.kind === 'note' && event.label === 'continued_from')?.text);
  return validRun(from) && !seen.includes(from) ? from : undefined;
}
function EarlierWork({ project, run, active, seen }: { project: string; run: number; active: boolean; seen: readonly number[] }) {
  const log = useTaskLog({ project, goal: 'theora-designer', task: 'designer', run }, active);
  return <RunWork log={log} project={project} active={active} seen={[...seen, run]} />;
}
/** Each linked run owns its own cursor. Continuation edges never broaden a GET to the Task. */
export function RunWork({ log, project, active, seen }: { log: TaskLog; project: string; active: boolean; seen: readonly number[] }) {
  const store = useConsoleData(), run = seen.at(-1);
  return <>
    {log.loading && <p role="status">{t('불러오는 중…')}</p>}
    {log.error && <Callout kind="error">{t('로그를 불러오지 못했습니다: ')}{log.error.message}
      <SmallLabelButton isDisabled={!active} onPress={() => store.logs.retry({ project, goal: 'theora-designer', task: 'designer', run })}>{t('다시 시도')}</SmallLabelButton>
    </Callout>}
    {log.runs.map(run => {
      const from = continuedFrom(run, seen);
      return <section key={run.run}>
        {from && <EarlierWork key={from} project={project} run={from} active={active} seen={seen} />}
        <h3 data-user>{String(run.header ?? `run ${run.run}`)}</h3>
        <WorkEvents project={project} events={run.events} active={active} />
      </section>;
    })}
  </>;
}
