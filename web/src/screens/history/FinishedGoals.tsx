import { useEffect, useRef, useState } from 'react';
import { Link } from 'react-aria-components';
import type { Address } from '../../app/address';
import { taskHref } from '../../app/address';
import { t } from '../../app/language';
import { useApi, useDataSelector, useFinishedHeads, usePanelRevision } from '../../data';
import type { Row } from '../../data/types';
import { Button, Icon, StatusIndicator } from '../../parts/controls';
import { TimeTag } from '../../parts/controls';
import { taskStatus } from '../../parts/controls/Status';
import { goalHref, goalNumber } from './types';
import type { Project, Task } from './types';

const taskTables = ['tasks', 'goals', 'task_edges', 'runs', 'run_control', 'human_questions', 'task_inputs'];
function useGoalTasks(project: string, goal: Row, open: boolean) {
  const api = useApi(), visible = useDataSelector(state => state.visible);
  const revision = usePanelRevision(project, taskTables);
  const rev = useDataSelector(state => state.sources[project]?.finished?.rev);
  const stamp = JSON.stringify([revision, rev]);
  type Entry = { stamp: string; tasks: readonly Task[]; done: boolean; retry: number; error?: string };
  const [entry, setEntry] = useState<Entry>();
  const cache = useRef<Entry | undefined>(undefined);
  const [retry, setRetry] = useState(0);
  const current = entry && (entry.stamp === stamp || entry.done && goal.status === 'done');
  const loading = open && visible && (!entry || entry.retry !== retry || !current && !entry.error);
  useEffect(() => {
    const previous = cache.current;
    if (!open || !visible) return;
    if (previous?.error && previous.retry === retry) return;
    if (previous && !previous.error && (previous.stamp === stamp || previous.done && goal.status === 'done')) return;
    const publish = (entry: Entry) => { cache.current = entry; setEntry(entry); };
    const controller = new AbortController();
    void api.get<{ status: string; tasks: readonly Task[] }>(`/api/goal-tasks/${encodeURIComponent(goal.id)}`,
      { project, signal: controller.signal }).then(data => {
        if (!controller.signal.aborted) publish({ stamp, tasks: data.tasks, done: data.status === 'done', retry });
      }, error => {
        if (!controller.signal.aborted) publish({ stamp, tasks: previous?.tasks ?? [], done: false, error: String(error.message), retry });
      });
    return () => controller.abort();
  }, [api, project, goal.id, goal.status, open, visible, stamp, retry]);
  return { entry, loading, retry: () => setRetry(value => value + 1) };
}
function FinishedGoal({ project, goal, address, projects, now, active }: {
  project: string; goal: Row; address: Address; projects: readonly Project[]; now: number; active: boolean;
}) {
  const [open, setOpen] = useState(false);
  const { entry, loading, retry } = useGoalTasks(project, goal, open && active);
  const title = String(goal.title ?? goal.id);
  const label = goalNumber(project, goal.seq, goal.id, projects);
  return <li>
    <div className="history-finished-row">
      <Button className="table-group-toggle" aria-label={`${label} | ${title}`} aria-expanded={open} onPress={() => {
        if (!open && entry?.error) retry();
        setOpen(!open);
      }}><Icon name="down" className={open ? '' : 'table-closed'} /></Button>
      <Link className="history-title history-clip" href={goalHref(goal.id, project)}>{label} · {title}</Link>
      <span aria-label={t('전체 {0} / 완료 {1}', Number(goal.total ?? 0), Number(goal.done ?? 0))}>{Number(goal.done ?? 0)}/{Number(goal.total ?? 0)}</span>
      <StatusIndicator status={goal.status === 'closed' ? 'closed' : 'done'} />
    </div>
    {open && <ul className="history-finished-tasks">
      {loading && <li role="status">{t('불러오는 중…')}</li>}
      {entry?.error && <li role="alert">{t('불러오지 못함 — 다시 펼치세요')} · {entry.error}</li>}
      {entry?.tasks.map(task => <li key={task.id} className="history-finished-row">
          <Link className="history-title history-clip" href={taskHref(`${goal.id}/${task.id}`, project, 'done', address.query)}>
            {task.seq ? `T-${task.seq}` : task.id} · {task.title}
          </Link>
          <StatusIndicator status={taskStatus(task)} />
          <TimeTag at={task.updated_at} now={now} />
        </li>)}
    </ul>}
  </li>;
}
function FinishedSource({ project, open, address, projects, now }: {
  project: string; open: boolean; address: Address; projects: readonly Project[]; now: number;
}) {
  const heads = useFinishedHeads(project, false, open);
  // A missing current-rev result means revalidation, not removal. Only a
  // successful response (including []) replaces the rendered Goal identities.
  const [previousRows, setPreviousRows] = useState(heads.rows);
  if (heads.rows && heads.rows !== previousRows) setPreviousRows(heads.rows);
  const rows = heads.rows ?? previousRows;
  return <>
    {heads.loading && <li role="status">{t('불러오는 중…')}</li>}
    {heads.error && <li role="alert">{project}: {t('불러오지 못함 — 다시 펼치세요')}</li>}
    {rows?.map(goal => <FinishedGoal key={goal.id} project={project} goal={goal} address={address} projects={projects} now={now} active={open} />)}
  </>;
}
export function FinishedGoals({ address, projects, now }: { address: Address; projects: readonly Project[]; now: number }) {
  const [open, setOpen] = useState(false);
  const sources = useDataSelector(state => Object.entries(state.sources)
    .filter(([project, source]) => (!address.project || project === address.project) && source.finished?.goals)
    .map(([project, source]) => ({ project, count: source.finished!.goals })));
  if (!sources.length) return null;
  return <section className="history-finished" aria-label={t('끝난 Goal')}>
    <Button className="history-finished-toggle" aria-expanded={open} onPress={() => setOpen(!open)}>
      <Icon name="down" className={open ? '' : 'table-closed'} />{t('끝난 Goal')} · {t('{0}개', sources.reduce((sum, source) => sum + source.count, 0))}
    </Button>
    <ul hidden={!open} className="history-finished-list">
      {sources.map(source => <FinishedSource key={source.project} project={source.project} open={open}
        address={address} projects={projects} now={now} />)}
    </ul>
  </section>;
}
