import { StrictMode } from 'react';
import { act, render, screen } from '@testing-library/react';
import { expect, it } from 'vitest';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../../data';
import { Requests } from '../../data/test-helpers';
import type { Row } from '../../data';
import type { DetailOptions, DetailResult, GoalDetail, TaskDetail } from './useTaskDetail';
import { useGoalDetail, useTaskDetail } from './useTaskDetail';

const target = { project: 'A', goal: 'g', id: 't' };
const question = (seq: number, chat?: number) => ({ seq, run: 10, summary: `Q${seq}`, instruction: '', reason: '', at: '2026-11-18', ...(chat ? { chat } : {}) });
const input = (id: number, body?: string) => ({ id, kind: 'tell', question: 0, at: '2026-11-18', ...(body === undefined ? {} : { body }) });
const task = (fields: Record<string, unknown> = {}) => ({ goal: 'g', id: 't', title: 'Task', status: 'ready', human_questions: [], pending_inputs: [], ...fields });
const detail = (fields: Record<string, unknown> = {}) => task({ spec: 'Task definition', runs: [], related: [], ...fields });
const goal = (fields: Record<string, unknown> = {}) => ({ id: 'g', project: '', title: 'Goal', summary: 'Summary', spec: 'Goal definition', design: 'Design', tasks: [task()], ...fields });
type Kind = 'task' | 'goal';
type Props = DetailOptions & { project?: string; id?: string; kind?: Kind };
function Result({ value }: { value: DetailResult<TaskDetail | GoalDetail> }) {
  return <output data-testid="detail">{JSON.stringify({ ...value, error: value.error?.message })}</output>;
}
function TaskConsumer({ project = 'A', id = 't', ...options }: Props) {
  return <Result value={useTaskDetail({ ...target, project, id }, options)} />;
}
function GoalConsumer({ project = 'A', id = 'g', ...options }: Props) {
  return <Result value={useGoalDetail({ project, id }, options)} />;
}
function fixture(kind: Kind = 'task', initial: Props = {}, strict = false) {
  const requests = new Requests(), store = new ConsoleStore(new ApiClient(requests.fetch));
  store.base({ sources: ['A', 'B'].map(project => ({ project, after: 1, snapshot: {
    tasks: [task()], goals: [{ id: 'g', title: 'Goal' }], graph_tasks: [], execution: { available: true, generation: 1 },
  } })) });
  store.setVisible(true);
  const tree = (props: Props) => <ConsoleDataProvider store={store}>
    {kind === 'task' ? <TaskConsumer {...props} /> : <GoalConsumer {...props} />}
  </ConsoleDataProvider>;
  const wrap = (props: Props) => strict ? <StrictMode>{tree(props)}</StrictMode> : tree(props);
  const rendered = render(wrap(initial));
  const show = (props: Props = {}) => rendered.rerender(wrap(props));
  const reply = async (index: number, data: unknown = kind === 'task' ? detail() : goal(), status = 200) => {
    await act(async () => { requests.calls[index].reply(data, status); });
  };
  return { store, requests, show, reply, unmount: rendered.unmount };
}
const view = () => JSON.parse(screen.getByTestId('detail').textContent ?? '{}') as {
  data?: Record<string, unknown>; loading: boolean; refreshing: boolean; stale: boolean; confirmed?: boolean; error?: string; updatedAt?: number;
};

it.each(['task', 'goal'] as const)('%s separates initial loading, refresh errors and successful manual-token consumption', async kind => {
  const { store, requests, show, reply } = fixture(kind);
  expect(requests.calls[0].path).toBe(`/api/${kind}/${kind === 'task' ? 'g/t' : 'g'}?project=A`);
  expect(view()).toMatchObject({ loading: true, refreshing: false, stale: true, confirmed: false });
  await reply(0);
  const confirmed = view().updatedAt;
  expect(confirmed).toEqual(expect.any(Number));
  expect(view()).toMatchObject({ loading: false, refreshing: false, stale: false, confirmed: true });
  show({ refreshToken: 1 });
  expect(view()).toMatchObject({ loading: false, refreshing: true, stale: true, confirmed: true, updatedAt: confirmed });
  await reply(1, { error: 'cannot read' }, 500);
  expect(view()).toMatchObject({ data: { spec: kind === 'task' ? 'Task definition' : 'Goal definition' }, error: 'cannot read', stale: true, confirmed: false, refreshing: false, updatedAt: confirmed });
  // Failure is not a cache hit, but unrelated rerenders do not spin a retry loop.
  act(() => store.tables({ project: 'A', tables: ['quotas'] }));
  show({ refreshToken: 1 });
  expect(requests.calls).toHaveLength(2);
  show({ active: false, refreshToken: 1 }); show({ refreshToken: 1 });
  expect(requests.calls).toHaveLength(3);
  expect(view()).toMatchObject({ refreshing: true, stale: true, confirmed: false });
  await reply(2);
  expect(view().error).toBeUndefined(); expect(view()).toMatchObject({ stale: false, confirmed: true });
  show({ active: false, refreshToken: 1 }); show({ refreshToken: 1 }); show({ refreshToken: 1 });
  expect(requests.calls).toHaveLength(3);
});

it.each([400, 404, 409, 500])('exposes an initial HTTP %s error without inventing detail or a successful revision', async status => {
  const { requests, reply, show } = fixture();
  await reply(0, { error: `failure ${status}` }, status);
  expect(view()).toMatchObject({ loading: false, refreshing: false, stale: true, error: `failure ${status}` });
  expect(view().data).toBeUndefined(); expect(view().updatedAt).toBeUndefined();
  show({ active: false }); show(); expect(requests.calls).toHaveLength(2);
  await reply(1); expect(view().stale).toBe(false);
});

it.each(['task', 'goal'] as const)('%s aborts incomplete demand on hide, recovers on return and does not reread a clean return', async kind => {
  const { store, requests, reply, show } = fixture(kind, { active: false });
  expect(requests.calls).toHaveLength(0);
  act(() => store.setVisible(false)); show();
  expect(requests.calls).toHaveLength(0);
  act(() => store.setVisible(true));
  expect(requests.calls).toHaveLength(1);
  act(() => store.setVisible(false));
  expect(requests.calls[0].init.signal?.aborted).toBe(true);
  await reply(0);
  expect(view().data).toBeUndefined(); expect(view().stale).toBe(true);
  act(() => store.setVisible(true));
  expect(requests.calls).toHaveLength(2);
  await reply(1);
  act(() => store.setVisible(false)); act(() => store.setVisible(true));
  show({ active: false }); show();
  expect(requests.calls).toHaveLength(2);
});

it.each(['task', 'goal'] as const)('%s retries a cancelled tab demand, including StrictMode effect replay', async kind => {
  const { requests, reply, show } = fixture(kind, {}, true);
  expect(requests.calls).toHaveLength(2);
  expect(requests.calls[0].init.signal?.aborted).toBe(true);
  show({ active: false });
  expect(requests.calls[1].init.signal?.aborted).toBe(true);
  await reply(0); await reply(1);
  show(); expect(requests.calls).toHaveLength(3);
  await reply(2); expect(view().stale).toBe(false);
});

it.each(['task', 'goal'] as const)('%s scopes responses and errors to target and source across A → B → A', async kind => {
  const { requests, reply, show } = fixture(kind);
  show({ project: 'B' }); expect(requests.calls[0].init.signal?.aborted).toBe(true);
  expect(view().data).toBeUndefined();
  await reply(1, kind === 'task' ? detail({ title: 'B value' }) : goal({ title: 'B value' }));
  await reply(0, { error: 'late A failure' }, 500);
  expect(view()).toMatchObject({ data: { title: 'B value', project: 'B' }, stale: false });
  expect(view().error).toBeUndefined();
  show({ id: 'other', project: 'B' });
  expect(view().data).toBeUndefined();
  expect(requests.calls[2].path).toBe(`/api/${kind}/${kind === 'task' ? 'g/other' : 'other'}?project=B`);
  show();
  await reply(2, kind === 'task' ? detail({ id: 'other', title: 'Old target' }) : goal({ id: 'other', title: 'Old target' }));
  expect(view().data).toBeUndefined();
  await reply(3); expect(view()).toMatchObject({ data: { project: 'A' }, stale: false });
});

it.each(['task', 'goal'] as const)('%s defers and coalesces relevant revisions/manual refresh while inactive, ignoring unrelated SSE', async kind => {
  const { store, requests, reply, show } = fixture(kind);
  await reply(0);
  act(() => {
    store.tables({ project: 'B', tables: ['tasks', 'goals'] });
    store.tables({ project: 'A', tables: ['quotas', 'events'] });
    store.rows({ source: 'A', engine: { state: 'running' } });
  });
  expect(requests.calls).toHaveLength(1);
  show({ active: false });
  act(() => {
    store.tables({ project: 'A', tables: ['tasks'] });
    store.tables({ project: 'A', tables: ['tasks'] });
  });
  show({ active: false, refreshToken: 2 });
  expect(requests.calls).toHaveLength(1); expect(view().stale).toBe(true);
  show({ refreshToken: 2 });
  expect(requests.calls).toHaveLength(2); await reply(1);
  show({ active: false, refreshToken: 2 }); show({ refreshToken: 2 });
  expect(requests.calls).toHaveLength(2);
  act(() => store.setVisible(false));
  act(() => store.tables({ project: 'A', tables: ['goals', 'tasks'] }));
  expect(requests.calls).toHaveLength(2);
  act(() => store.setVisible(true)); await reply(2);
  expect(requests.calls).toHaveLength(3); expect(view().stale).toBe(false);
});

it.each(['task', 'goal'] as const)('%s keeps the first read running when SSE overtakes it, replays snapshot observations, and runs one follow-up', async kind => {
  const { store, requests, reply, show } = fixture(kind);
  act(() => {
    store.rows({ source: 'A', tasks: [task({ title: 'Live Task', status: 'running' })], goals: [{ id: 'g', title: 'Live Goal', status: 'running' }] });
    store.tables({ project: 'A', tables: ['tasks'] });
    store.tables({ project: 'A', tables: ['tasks'] });
  });
  expect(requests.calls).toHaveLength(1);
  expect(requests.calls[0].init.signal?.aborted).toBe(false);
  await reply(0);
  expect(view()).toMatchObject({
    data: { title: kind === 'task' ? 'Live Task' : 'Live Goal', status: 'running' },
    stale: true, confirmed: true, refreshing: true,
  });
  expect(requests.calls).toHaveLength(2);
  show({ refreshToken: 1 });
  expect(requests.calls[1].init.signal?.aborted).toBe(false);
  await reply(1);
  expect(view().stale).toBe(true);
  expect(requests.calls).toHaveLength(3);
  await reply(2); expect(view().stale).toBe(false);
  show({ active: false, refreshToken: 1 }); show({ refreshToken: 1 });
  expect(requests.calls).toHaveLength(3);
  // Even a value-equal base requires revalidation (missed tables recovery).
  act(() => store.base({ sources: [{ project: 'A', after: 99, snapshot: store.getSnapshot().sources.A }] }));
  expect(requests.calls).toHaveLength(4); await reply(3);
});

it('uses newer Task SSE state without replacing detail-owned input bodies or position-independent question links', async () => {
  const { store, requests, reply } = fixture();
  const full = detail({ human_questions: [question(1, 51), question(2, 51), question(3, 51)], pending_inputs: [input(7, 'full input')], spec: 'Full spec', switch_wait: true });
  const summary = task({ status: 'running', title: 'Live', human_questions: [question(1), question(2), question(3, 51)], pending_inputs: [input(7)] });
  act(() => {
    store.rows({ source: 'A', tasks: [task({ ...summary, human_questions: [question(1), question(2), question(3), question(4, 51)] })] });
    store.rows({ source: 'A', tasks: [task({ ...summary, human_questions: [question(1), question(2), question(3), question(4), question(5, 51)] })], execution: { available: true, generation: 4 } });
  });
  await reply(0, full);
  expect(view().data).toMatchObject({ title: 'Live', status: 'running', spec: 'Full spec', runs: [], related: [], pending_inputs: [input(7, 'full input')], human_questions: [question(1, 51), question(2, 51), question(3, 51), question(4, 51), question(5, 51)], execution_control: { generation: 4 } });
  expect(view().data?.switch_wait).toBeUndefined();
  act(() => store.rows({ source: 'A', tasks: [task({ ...summary, human_questions: [question(2), question(3), question(4, 51)], pending_inputs: [input(8)] })] }));
  expect(view().data).toMatchObject({ human_questions: [question(2, 51), question(3, 51), question(4, 51)], pending_inputs: [input(7, 'full input')] });
  act(() => {
    store.rows({ source: 'A', tasks: [task({ ...summary, human_questions: [question(2), question(4), question(6, 51)] })] });
    store.rows({ source: 'A', tasks: [task({ ...summary, human_questions: [question(4), question(6), question(7, 51)] })] });
  });
  expect(view().data?.human_questions).toEqual([question(4, 51), question(6, 51), question(7, 51)]);
  act(() => store.rows({ source: 'A', tasks: [task({ ...summary, human_questions: [], pending_inputs: [] })] }));
  expect(view().data).toMatchObject({ human_questions: [], pending_inputs: [input(7, 'full input')] });
  expect(requests.calls).toHaveLength(1);
  act(() => store.tables({ project: 'A', tables: ['task_inputs', 'design_turns'] }));
  await reply(1, detail({ human_questions: [], pending_inputs: [input(8, 'new full input')] }));
  expect(view().data).toMatchObject({ human_questions: [], pending_inputs: [input(8, 'new full input')] });
});

it.each(['done', 'closed'] as const)('removes all retained question links on %s, not just a particular question position', async ended => {
  const { store, reply } = fixture();
  await reply(0, detail({ human_questions: [question(1, 51), question(2, 51)] }));
  act(() => store.rows({ source: 'A', tasks: [task({ status: ended === 'done' ? 'done' : 'blocked', closed: ended === 'closed', human_questions: [question(1), question(2)] })] }));
  expect(view().data?.human_questions).toEqual([question(1), question(2)]);
});

it('trusts fresh HTTP over pre-request summaries and applies later graph/Goal rows without losing definitions', async () => {
  const { store, requests, reply } = fixture('goal');
  await reply(0, goal({ title: 'Fresh Goal', issue_close_failed: 12, tasks: [task({ title: 'Fresh Task' })] }));
  expect(view().data).toMatchObject({ title: 'Fresh Goal', tasks: [{ title: 'Fresh Task' }] });
  act(() => store.rows({ source: 'A', goals: [{ id: 'g', title: 'Live Goal', status: 'running' }], tasks: [task({ title: 'Live Task', status: 'running' })], execution: { generation: 5 } }));
  expect(view().data).toMatchObject({ title: 'Live Goal', spec: 'Goal definition', design: 'Design', tasks: [{ title: 'Live Task', status: 'running', project: 'A', execution_control: { generation: 5 } }], execution: { generation: 5 } });
  expect(requests.calls).toHaveLength(1);
  expect(view().data?.issue_close_failed).toBeUndefined();
  act(() => store.rows({ source: 'A', removed: { tasks: [{ goal: 'g', id: 't' }] }, graph_tasks: [task({ title: 'Graph Task', status: 'paused' }) as Row] }));
  expect(view().data).toMatchObject({ tasks: [{ title: 'Graph Task', status: 'paused' }] });
});

it.each([false, true])('updates Goal Task input metadata from live rows without a GET, and rereads on consoleTaskRows tables including after failure (early=%s)', async early => {
  const { store, requests, reply, show } = fixture('goal');
  const publishRows = (pending_inputs: ReturnType<typeof input>[]) => act(() => {
    store.rows({ source: 'A', tasks: [task({ pending_inputs })] });
  });
  if (early) publishRows([input(7)]);
  await reply(0);
  if (!early) publishRows([input(7)]);
  expect(view()).toMatchObject({ stale: false, data: { tasks: [{ project: 'A', pending_inputs: [input(7)] }] } });
  expect(requests.calls).toHaveLength(1);
  show({ active: false });
  publishRows([]);
  show();
  expect(view()).toMatchObject({ stale: false, data: { tasks: [{ pending_inputs: [] }] } });
  expect(requests.calls).toHaveLength(1);

  act(() => store.tables({ project: 'A', tables: ['events', 'quotas', 'usage'] }));
  expect(requests.calls).toHaveLength(1);

  for (const table of ['task_edges', 'runs', 'run_control', 'human_questions', 'task_inputs']) {
    const before = requests.calls.length;
    act(() => store.tables({ project: 'A', tables: [table] }));
    expect(requests.calls).toHaveLength(before + 1);
    await reply(before, table === 'runs' ? { error: 'temporary' } : goal({ tasks: [task({ pending_inputs: [input(9)] })] }), table === 'runs' ? 500 : 200);
  }
  expect(view()).toMatchObject({ stale: false, data: { tasks: [{ pending_inputs: [input(9)] }] } });
});

it('preserves fetched touches on lean SSE row updates without a GET, and replaces them when the server sends empty touches', async () => {
  const { store, requests, reply } = fixture();
  await reply(0, detail({ spec: 'Original detail body only', touches: ['original/detail.go'] }));
  expect(view().data).toMatchObject({ spec: 'Original detail body only', touches: ['original/detail.go'] });

  // Lean snapshot row omits spec and touches: metadata updates without forcing a detail GET.
  act(() => store.rows({ source: 'A', tasks: [task({ title: 'Lean metadata update', attempt: 2 })] }));
  expect(requests.calls).toHaveLength(1);
  expect(view().data).toMatchObject({
    title: 'Lean metadata update', attempt: 2,
    spec: 'Original detail body only', touches: ['original/detail.go'],
  });

  // Server detail refresh with explicit empty touches replaces the old touches list.
  act(() => store.tables({ project: 'A', tables: ['tasks'] }));
  expect(requests.calls).toHaveLength(2);
  await reply(1, detail({ spec: 'Changed detail body only', touches: [] }));
  expect(view().data).toMatchObject({ spec: 'Changed detail body only', touches: [] });

  // Subsequent lean row preserves the explicit empty touches.
  act(() => store.rows({ source: 'A', tasks: [task({ title: 'After empty touches', attempt: 3 })] }));
  expect(requests.calls).toHaveLength(2);
  expect(view().data).toMatchObject({ title: 'After empty touches', touches: [] });
});

it('ignores late success after unmount and cancellation caused by address change is not successful reuse', async () => {
  const { store, requests, reply, show, unmount } = fixture();
  act(() => store.api.setAddress('another route'));
  await act(async () => { await Promise.resolve(); });
  expect(view()).toMatchObject({ stale: true, loading: false });
  expect(view().error).toBeUndefined();
  show({ active: false }); show(); expect(requests.calls).toHaveLength(2);
  await reply(1); expect(view().stale).toBe(false);
  show({ refreshToken: 1 }); unmount();
  expect(requests.calls[2].init.signal?.aborted).toBe(true);
  await reply(2);
  expect(screen.queryByTestId('detail')).toBeNull();
});
