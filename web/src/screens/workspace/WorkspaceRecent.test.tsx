import { act, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, expect, it } from 'vitest';
import { Shell } from '../../shell/Shell';
import { WorkspaceScreen } from './WorkspaceScreen';
import { readFixture } from './test-harness';
import { targetKey } from './types';

beforeEach(() => { localStorage.clear(); history.replaceState({}, '', '/?project=A'); window.innerWidth = 1440; });
function recentFixture() {
  const f = readFixture();
  const goals = Array.from({ length: 100 }, (_, index) => ({ id: `ended-${index}`, seq: index + 1,
    title: `Ended ${index}`, status: 'done', done: 1, total: 1 }));
  const groups = [...goals].reverse().slice(0, 50).map(goal => ({ project: 'A', goal: goal.id,
    activity_at: new Date(Date.UTC(2026, 0, goal.seq)).toISOString() }));
  f.seed('A', { goals: [], tasks: [], finished: { rev: 'hundred', goals: goals.length } });
  const request = (prefix: string) => f.requests.calls.find(call => call.path.startsWith(prefix))!;
  const mount = () => render(<Shell><WorkspaceScreen /></Shell>, { wrapper: f.SummaryWrapper });
  const list = () => within(screen.getByRole('region', { name: 'Goal 목록' }));
  const replyLists = async (attention = false) => act(async () => {
    request('/api/design').reply({ projects: [{ id: 'A' }, { id: 'B' }], chats: attention
      ? [{ id: 8, project: 'A', goal: 'ended-0', title: 'Ended 0', asks: 1 }] : [] });
    request('/api/project-board').reply({ goals });
  });
  const replyHistory = async (missingTime = false) => act(async () => request('/api/project-done').reply({
    groups: groups.map((group, index) => missingTime && index === 0 ? { ...group, activity_at: '' } : group),
    page: 1, total: goals.length, projects: [{ id: 'A' }],
  }));
  return { ...f, goals, mount, list, request, replyLists, replyHistory };
}

it.each(['default', 'remembered', 'attention'] as const)(
  'bounds displayed ended Goals and default candidates to the recent page without losing %s identity', async mode => {
  const f = recentFixture();
  if (mode === 'remembered') localStorage.setItem('workspace:last-goal:A', targetKey({ project: 'A', kind: 'goal', goal: 'ended-0' }));
  f.mount(); await f.replyLists(mode === 'attention'); await f.replyHistory();
  const expected = ['Ended 99', 'Ended 98', 'Ended 97', 'Ended 96', 'Ended 95'];
  const titles = f.list().getAllByRole('button', { name: /Ended / }).map(button => within(button).getByText(/^Ended \d+$/).textContent);
  expect(titles).toEqual(mode === 'attention' ? ['Ended 0', ...expected] : expected);
  expect(f.list().queryByText('최근 활동 미확인')).toBeNull();
  expect(f.list().getByRole('link', { name: '작업 이력에서 더 보기' }).getAttribute('href')).toBe('/done?project=A');
  const selected = mode === 'default' ? f.goals[99] : f.goals[0];
  await waitFor(() => expect(f.requests.calls.filter(call => call.path.startsWith('/api/goal/')).map(call => call.path))
    .toEqual([`/api/goal/${selected.id}?project=A`]));
  await act(async () => f.request('/api/goal/').reply({ ...selected, project: 'A', design: '', spec: '', tasks: [
    { id: 'done', goal: selected.id, project: 'A', title: 'Done', status: 'done', seq: 1, human_questions: [], pending_inputs: [] },
  ] }));
  expect(within(screen.getByRole('region', { name: 'Goal 진행' })).getByRole('heading', { name: selected.title })).toBeTruthy();
  expect(f.requests.calls.filter(call => call.path.startsWith('/api/project-done'))).toHaveLength(1);
  expect(f.requests.calls.filter(call => call.path.startsWith('/api/project-board'))).toHaveLength(1);
});

it.each(['missing time', 'history failure'] as const)(
  'keeps a real %s visible as unconfirmed status and a history link rather than enumerating every ended identity', async mode => {
  const f = recentFixture(); f.mount(); await f.replyLists();
  if (mode === 'history failure') await act(async () => f.request('/api/project-done').reply({ error: 'history offline' }, 500));
  else await f.replyHistory(true);
  expect(f.list().getByText('최근 활동 미확인').closest('[role="status"]')).toBeTruthy();
  expect(f.list().queryByText('Goal이 없습니다.')).toBeNull();
  expect(f.list().queryAllByRole('button', { name: /Ended / })).toHaveLength(mode === 'history failure' ? 0 : 5);
  expect(f.list().getByRole('link', { name: '작업 이력에서 더 보기' })).toBeTruthy();
});

it('shows loading before first reply, hides unconfirmed notices while refreshing confirmed lists, and shows warning on failure', async () => {
  const f = recentFixture(); f.mount();
  expect(f.list().queryByText(/일부 자료 미확인/)).toBeNull();
  expect(f.list().queryByText('Goal이 없습니다.')).toBeNull();
  expect(f.list().getByText('불러오는 중').closest('[role="status"]')).toBeTruthy();
  expect(f.list().getByText('최근 활동 미확인')).toBeTruthy();
  await f.replyLists(); await f.replyHistory();
  expect(f.list().queryByText(/일부 자료 미확인/)).toBeNull();
  expect(f.list().queryByText('불러오는 중')).toBeNull();
  expect(f.list().queryByText('최근 활동 미확인')).toBeNull();
  expect(f.list().getByRole('button', { name: /Ended 99/ })).toBeTruthy();
  act(() => {
    f.store.tables({ project: 'A', tables: ['design_chats', 'tasks'] });
    f.store.rows({ source: 'A', finished: { rev: 'hundred-2', goals: f.goals.length } });
  });
  const refreshDesign = f.requests.calls.filter(call => call.path === '/api/design').at(-1)!;
  const refreshHistory = f.requests.calls.filter(call => call.path.startsWith('/api/project-done')).at(-1)!;
  expect(f.list().queryByText(/일부 자료 미확인/)).toBeNull();
  expect(f.list().queryByText('불러오는 중')).toBeNull();
  expect(f.list().queryByText('최근 활동 미확인')).toBeNull();
  expect(f.list().getByRole('button', { name: /Ended 99/ })).toBeTruthy();
  act(() => f.store.tables({ project: 'A', tables: ['design_chats'] }));
  expect(refreshDesign.init.signal?.aborted).toBe(false);
  await act(async () => {
    refreshDesign.reply({ error: 'chats down' }, 500);
    refreshHistory.reply({ error: 'history down' }, 500);
  });
  const followUpDesign = f.requests.calls.filter(call => call.path === '/api/design').at(-1)!;
  expect(followUpDesign).not.toBe(refreshDesign);
  expect(f.list().getByText(/일부 자료 미확인/)).toBeTruthy();
  expect(f.list().getByText(/chats down/)).toBeTruthy();
  expect(f.list().queryByText('불러오는 중')).toBeNull();
  await act(async () => followUpDesign.reply({ error: 'chats down' }, 500));
  expect(f.list().getByText(/일부 자료 미확인/)).toBeTruthy();
  expect(f.list().queryByText('불러오는 중')).toBeNull();
  expect(f.list().getByText('최근 활동 미확인')).toBeTruthy();
});
