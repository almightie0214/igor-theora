import type { ReactNode } from 'react';
import { t } from '../../app/language';
import { useDataSelector } from '../../data';
import { SmallLabelButton, StatusIndicator } from '../../parts/controls';
import { Markdown, SourceBox } from '../../parts/surfaces';
import type { MarkdownContext } from '../../parts/surfaces';
import { DataTable } from '../../parts/table';
import type { TableColumn } from '../../parts/table';
import { dateAt, processText, roleName, stageName, statusName, taskLabel, taskStatus } from './labels';
import { TimeTag } from '../../parts/controls';
import type { Task, TaskTarget } from './types';
import type { TaskDetail } from './useTaskDetail';
import './content.css';

export type DetailRun = {
  id: number; attempt: number; round: number; stage: string; status: string; failure: string;
  started_at?: string; finished_at?: string; uncached: number; output: number;
};
export type OverviewTask = TaskDetail & {
  brief?: { why: string; what: string; how: string } | null; goal_summary?: string;
  attempt?: number; round?: number; touches?: readonly string[]; merged_commit?: string;
  before?: readonly string[]; after?: readonly string[]; related?: readonly Task[];
  execution_before?: readonly Task[]; runs?: readonly DetailRun[];
};
export type OpenTask = (target: TaskTarget) => void;
export function useDetailMarkdown(project: string): MarkdownContext {
  const projects = useDataSelector(state => Object.entries(state.sources).map(([id, source]) => ({
    id, name: String(source.project?.name ?? id), current: id === state.currentProject,
  })));
  return { project, projects };
}

function RelatedTask({ task, project, onOpenTask }: { task: Task; project: string; onOpenTask: OpenTask }) {
  return <span className="detail-related-task"><SmallLabelButton onPress={() => onOpenTask({ project, goal: task.goal, id: task.id })}>
    {taskLabel(task)}</SmallLabelButton><StatusIndicator status={taskStatus(task)} /></span>;
}
function DependencyLinks({ ids = [], task, onOpenTask }: { ids?: readonly string[]; task: OverviewTask; onOpenTask: OpenTask }) {
  if (!ids.length) return <>{t('없음')}</>;
  return <>{ids.map(id => {
    const [goal, taskID] = id.includes('/') ? id.split('/') : [task.goal, id];
    const related = task.related?.find(row => row.goal === goal && row.id === taskID);
    return related ? <RelatedTask key={id} task={related} project={task.project} onOpenTask={onOpenTask} /> : <span key={id}>{id} </span>;
  })}</>;
}
function TaskTiming({ task, onOpenTask }: { task: OverviewTask; onOpenTask: OpenTask }) {
  const nodes = [<DependencyLinks ids={task.before} task={task} onOpenTask={onOpenTask} />,
    <DependencyLinks ids={task.after} task={task} onOpenTask={onOpenTask} />,
    <StatusIndicator status={taskStatus(task)} />, processText(task.attempt, task.round)];
  const sentence = t('선행 {0} 다음 · 후행 {1} 전 · {2} · {3}', '{0}', '{1}', '{2}', '{3}');
  return <>{sentence.split(/(\{[0-3]\})/).map((part, index) => <span key={index}>
    {/^\{[0-3]\}$/.test(part) ? nodes[Number(part[1])] : part}
  </span>)}</>;
}
function overviewRows(task: OverviewTask, onOpenTask: OpenTask, context: MarkdownContext) {
  const brief = task.brief ?? { why: task.goal_summary || task.goal_title || '', what: task.title, how: t('spec 원문 참고') };
  const run = task.runs?.at(-1);
  const markdown = (text: string, key: string) => <Markdown text={text} {...context} scope={`brief/${task.goal}/${task.id}/${key}`} />;
  const rows: [string, string, ReactNode][] = [
    ['why', t('왜'), markdown(brief.why, 'why')], ['what', t('무엇을'), markdown(brief.what, 'what')], ['how', t('어떻게'), markdown(brief.how, 'how')],
    ['who', t('누가'), <>{t('{0}가 구현하고 {1}가 검토합니다', roleName('implementer'), roleName('reviewer'))} · {run
      ? `${stageName(run.stage)} · ${processText(run.attempt, run.round)} · ${statusName(run.status)}` : t('run 없음')}</>],
    ['when', t('언제'), <TaskTiming task={task} onOpenTask={onOpenTask} />],
    ['where', t('어디서'), <><code>theora/{task.goal}/{task.id}/a{task.attempt ?? 0}</code> <code>goal/{task.goal}</code><br />
      touches: {task.touches?.join(', ')}<br />merged_commit: <code>{task.merged_commit || '—'}</code></>],
  ];
  return rows.map(([id, label, content]) => ({ id, textValue: label, value: { label, content } }));
}
function runColumns(now: number): TableColumn<DetailRun>[] {
  const number = (id: 'id' | 'attempt' | 'round' | 'uncached' | 'output', label: string): TableColumn<DetailRun> =>
    ({ id, label, minWidth: 64, kind: 'number', rowHeader: id === 'id', render: run => run[id], sortValue: run => run[id] });
  const time = (id: 'started_at' | 'finished_at', label: string): TableColumn<DetailRun> => ({
    id, label, minWidth: 120, render: run => <TimeTag at={run[id]} now={now} />, sortValue: run => dateAt(run[id])?.getTime(),
  });
  return [number('id', 'run'), number('attempt', t('시도')), number('round', t('회차')),
    { id: 'stage', label: t('단계'), minWidth: 100, render: run => stageName(run.stage), sortValue: run => stageName(run.stage) },
    { id: 'status', label: t('상태'), minWidth: 80, render: run => statusName(run.status), sortValue: run => statusName(run.status) },
    { id: 'failure', label: t('실패'), minWidth: 160, render: run => run.failure && <details className="detail-run-failure">
      <summary>{run.failure.split('\n')[0]}</summary><SourceBox text={run.failure} />
    </details>, sortValue: run => run.failure },
    time('started_at', t('시작')), time('finished_at', t('종료')), number('uncached', t('비캐시 입력')), number('output', t('출력'))];
}
export function OverviewTab({ task, onOpenTask, now }: { task: OverviewTask; onOpenTask: OpenTask; now: number }) {
  const columns = runColumns(now), context = useDetailMarkdown(task.project);
  return <div className="detail-content">
    {task.execution && <section><h3>{t('시작 범위')}</h3>
      <p>{t('이 Task와 필요한 미완료 선행 Task 전체를 시작합니다. 종료는 이 Task만 대상으로 합니다.')}</p>
      {task.execution_before?.length ? task.execution_before.map(dep => <RelatedTask key={`${dep.goal}/${dep.id}`} task={dep} project={task.project} onOpenTask={onOpenTask} />) : t('미완료 선행 없음')}
    </section>}
    <DataTable label={t('Task 개요')} widthKey="detail-overview" room="content" saved={['item']}
      columns={[
        { id: 'item', label: t('항목'), minWidth: 80, rowHeader: true, render: row => row.label, sortValue: row => row.label },
        { id: 'content', label: t('내용'), minWidth: 260, render: row => row.content },
      ]} items={overviewRows(task, onOpenTask, context)} />
    <details><summary>{t('완료 조건 · 변경 허용 경로 · spec 원문')}</summary>
      <Markdown text={task.spec} {...context} scope={`task-spec/${task.goal}/${task.id}`} />
    </details>
    <DataTable label={t('run 이력')} widthKey="detail-runs" room="failure" saved={columns.filter(col => col.id !== 'failure').map(col => col.id)}
      columns={columns} items={(task.runs ?? []).map(run => ({ id: run.id, textValue: String(run.id), value: run }))} emptyState={t('run 없음')} />
  </div>;
}
