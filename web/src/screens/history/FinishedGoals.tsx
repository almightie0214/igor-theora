import { useEffect, useState, useSyncExternalStore } from 'react';
import { Link } from 'react-aria-components';
import type { Address } from '../../app/address';
import { t } from '../../app/language';
import { RoundReader, useApi, useDataSelector, useFinishedHeads, usePanelRevision } from '../../data';
import type { Row } from '../../data/types';
import { Button, Icon, StatusIndicator } from '../../parts/controls';
import { TimeTag } from '../../parts/controls';
import { taskStatus } from '../../parts/controls/Status';
import { goalLabel, taskLabel } from '../board/model';
import type { ProjectPrefix } from '../board/model';
import { taskDetailHref } from '../detail/navigation';
import { goalHref } from './types';
import type { Task } from './types';

const taskTables = ['tasks', 'goals', 'task_edges', 'runs', 'run_control', 'human_questions', 'task_inputs'];
type GoalTasks = { stamp: string; tasks: readonly Task[]; done: boolean };
function useGoalTasks(project: string, goal: Row, open: boolean) {
  const api = useApi(), visible = useDataSelector(state => state.visible);
  const revision = usePanelRevision(project, taskTables);
  const rev = useDataSelector(state => state.sources[project]?.finished?.rev);
  const stamp = JSON.stringify([revision, rev]);
  const target = JSON.stringify([project, goal.id]);
  const [reader] = useState(() => new RoundReader<GoalTasks>());
  const [retry, setRetry] = useState(0);
  const snapshot = useSyncExternalStore(reader.subscribe, reader.getSnapshot, reader.getSnapshot);
  // Received done tasks for a done Goal never revalidate on later signals.
  const locked = snapshot.target === target && !snapshot.error && Boolean(snapshot.data?.done && goal.status === 'done');
  const signal = locked ? snapshot.data!.stamp : stamp;
  useEffect(() => {
    reader.sync({
      target, signal, visible: open && visible, refresh: retry,
      run: async (abort, previous) => {
        if (previous?.done && goal.status === 'done') return { ...previous, stamp: signal };
        const data = await api.get<{ status: string; tasks: readonly Task[] }>(
          `/api/goal-tasks/${encodeURIComponent(goal.id)}`, { project, signal: abort });
        return { stamp: signal, tasks: data.tasks, done: data.status === 'done' };
      },
    });
  }, [reader, api, project, goal.id, goal.status, target, signal, open, visible, retry]);
  useEffect(() => () => reader.pause(), [reader]);
  const state = reader.project(target, signal, retry);
  const entry = state.data || state.error ? { tasks: state.data?.tasks ?? [], error: state.error?.message } : undefined;
  return { entry, loading: state.running, retry: () => setRetry(value => value + 1) };
}
function FinishedGoal({ project, goal, address, projects, now, active }: {
  project: string; goal: Row; address: Address; projects: readonly ProjectPrefix[]; now: number; active: boolean;
}) {
  const [open, setOpen] = useState(false);
  const { entry, loading, retry } = useGoalTasks(project, goal, open && active);
  const title = String(goal.title ?? '');
  const label = goalLabel({ project, id: goal.id, seq: goal.seq }, projects);
  return <li>
    <div className="history-finished-row">
      <Button className="table-group-toggle" aria-label={[label, title].filter(Boolean).join(' | ')} aria-expanded={open} onPress={() => {
        if (!open && entry?.error) retry();
        setOpen(!open);
      }}><Icon name="down" className={open ? '' : 'table-closed'} /></Button>
      <Link className="history-title history-clip" href={goalHref(goal.id, project)}>{[label, title].filter(Boolean).join(' · ')}</Link>
      <span aria-label={t('전체 {0} / 완료 {1}', Number(goal.total ?? 0), Number(goal.done ?? 0))}>{Number(goal.done ?? 0)}/{Number(goal.total ?? 0)}</span>
      <StatusIndicator status={goal.status === 'closed' ? 'closed' : 'done'} />
    </div>
    {open && <ul className="history-finished-tasks">
      {loading && <li role="status">{t('불러오는 중…')}</li>}
      {entry?.error && <li role="alert">{t('불러오지 못함 — 다시 펼치세요')} · {entry.error}</li>}
      {entry?.tasks.map(task => <li key={task.id} className="history-finished-row">
          <Link className="history-title history-clip" href={taskDetailHref({ project, goal: String(goal.id), id: task.id }, address)}>
            {[taskLabel(task), task.title].filter(Boolean).join(' · ')}
          </Link>
          <StatusIndicator status={taskStatus(task)} />
          <TimeTag at={task.updated_at} now={now} />
        </li>)}
    </ul>}
  </li>;
}
function FinishedSource({ project, open, address, projects, now }: {
  project: string; open: boolean; address: Address; projects: readonly ProjectPrefix[]; now: number;
}) {
  const heads = useFinishedHeads(project, false, open);
  return <>
    {heads.loading && <li role="status">{t('불러오는 중…')}</li>}
    {heads.error && <li role="alert">{project}: {t('불러오지 못함 — 다시 펼치세요')}</li>}
    {heads.rows?.map(goal => <FinishedGoal key={goal.id} project={project} goal={goal} address={address} projects={projects} now={now} active={open} />)}
  </>;
}
export function FinishedGoals({ address, projects, now }: { address: Address; projects: readonly ProjectPrefix[]; now: number }) {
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
