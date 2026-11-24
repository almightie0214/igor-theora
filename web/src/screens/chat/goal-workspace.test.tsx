import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { Requests } from '../../data/test-helpers';
import { readFixture } from '../workspace/test-harness';
import { head, task } from '../workspace/screen-fixture';
import { WorkspaceScreen } from '../workspace/WorkspaceScreen';

beforeEach(() => { localStorage.clear(); history.replaceState({}, '', '/goal/g?project=A'); window.innerWidth = 1000; });
function goalFixture() {
  const requests = new Requests();
  const f = readFixture(async (path, init) => {
    if (init.method !== 'POST' && path === '/api/settings') return Response.json({ roles: {}, models: {} });
    const url = new URL(path, 'http://fixture'), project = url.searchParams.get('project') || 'A';
    if (url.pathname === '/api/design') return Response.json({ chats: ['A', 'B'].map(project => ({ id: 8, project, title: `${project} room`, goal: 'g' })), projects: [{ id: 'A' }, { id: 'B' }] });
    if (url.pathname.startsWith('/api/design/')) return Response.json({ chat: { id: 8, project, goal: 'g', title: `${project} room` }, turns: [], drafts: [] });
    if (url.pathname.startsWith('/api/goal/')) return requests.fetch(path, init);
    throw new Error(`Unexpected read ${path}`);
  });
  f.seed('A', { goals: [head()], tasks: [task()], graph_tasks: [{ ...task('u'), status: 'done', updated_at: '2026-01-01T00:02:00Z' }] });
  f.seed('B', { goals: [head('g', 'B')], tasks: [task('t', 'g', 'B')] });
  const mount = () => {
    const mounted = render(<WorkspaceScreen />, { wrapper: f.SummaryWrapper });
    act(() => window.dispatchEvent(new Event('resize'))); return mounted;
  };
  return { ...f, requests, mount };
}
const done = (id: string, project = 'A') => ({ ...task(id, 'g', project), status: 'done', updated_at: '2026-01-01T00:03:00Z' });
const goalReply = (project: string, tasks = [done('t', project), done('u', project)]) => ({ id: 'g', project, title: `${project} g`, tasks, spec: '', design: '' });
const chatPane = () => screen.getByRole('region', { name: 'Goal 대화' });

it('shares one full Goal read across panels/tabs and retains completed Task news absent from base', async () => {
  const f = goalFixture(), user = userEvent.setup(); f.mount();
  expect(f.requests.calls).toHaveLength(1); expect(f.requests.calls[0].path).toBe('/api/goal/g?project=A');
  await user.click(screen.getByRole('tab', { name: '대화' }));
  expect(within(chatPane()).getByRole('link', { name: /A g u.*완료/ })).toBeTruthy();
  await act(async () => f.requests.calls[0].reply(goalReply('A')));
  expect(within(chatPane()).getByRole('link', { name: /A g t.*완료/ })).toBeTruthy();
  await user.click(screen.getByRole('tab', { name: '진행' }));
  expect(screen.getByRole('button', { name: 'A g t' })).toBeTruthy();
  await user.click(screen.getByRole('tab', { name: '대화' })); expect(f.requests.calls).toHaveLength(1);
  act(() => f.store.rows({ source: 'A', tasks: [], graph_tasks: [], removed: { tasks: [{ id: 't', goal: 'g' }], graph_tasks: [{ id: 'u', goal: 'g' }] } }));
  expect(f.store.getSnapshot().sources.A.tasks).toEqual([]); expect(f.store.getSnapshot().sources.A.graph_tasks).toEqual([]);
  expect(within(chatPane()).getAllByRole('link', { name: /완료/ })).toHaveLength(2); expect(f.requests.calls).toHaveLength(1);
});
it('cancels a switched sources Goal read and ignores its late response while same-id foreign data stays isolated', async () => {
  const f = goalFixture(); f.mount(); expect(f.requests.calls).toHaveLength(1);
  act(() => { history.pushState({}, '', '/goal/g?project=A&source=B'); window.dispatchEvent(new PopStateEvent('popstate')); });
  await waitFor(() => expect(f.requests.calls).toHaveLength(2));
  expect(f.requests.calls[0].init.signal?.aborted).toBe(true); expect(f.requests.calls[1].path).toBe('/api/goal/g?project=B');
  await act(async () => { f.requests.calls[1].reply(goalReply('B')); f.requests.calls[0].reply(goalReply('A')); });
  await userEvent.setup().click(screen.getByRole('tab', { name: '대화' }));
  expect(within(chatPane()).getByRole('link', { name: /B g t.*완료/ })).toBeTruthy();
  expect(within(chatPane()).queryByRole('link', { name: /A g t/ })).toBeNull();
});
it('exposes shared read failures without erasing Task news and cancels/refills only visible Goal area demand', async () => {
  window.innerWidth = 390; const f = goalFixture(), user = userEvent.setup(); f.mount();
  await act(async () => f.requests.calls[0].reply(goalReply('A')));
  await user.click(screen.getByRole('tab', { name: '대화' }));
  act(() => f.store.tables({ project: 'A', tables: ['tasks'] })); expect(f.requests.calls).toHaveLength(2);
  await act(async () => f.requests.calls[1].reply({ error: 'goal unavailable' }, 500));
  expect(within(chatPane()).getByRole('alert').textContent).toContain('goal unavailable');
  expect(within(chatPane()).getAllByRole('link', { name: /완료/ })).toHaveLength(2);
  await user.click(within(chatPane()).getByRole('button', { name: '다시 시도' })); expect(f.requests.calls).toHaveLength(3);
  act(() => f.store.setVisible(false)); expect(f.requests.calls[2].init.signal?.aborted).toBe(true);
  await act(async () => f.requests.calls[2].reply(goalReply('B')));
  act(() => f.store.setVisible(true)); await waitFor(() => expect(f.requests.calls).toHaveLength(4));
  await act(async () => f.requests.calls[3].reply(goalReply('A')));
  await user.click(screen.getByRole('button', { name: '뒤로' }));
  const count = f.requests.calls.length;
  act(() => f.store.tables({ project: 'A', tables: ['tasks'] })); expect(f.requests.calls).toHaveLength(count);
  await user.click(within(screen.getByRole('region', { name: 'Goal 목록' })).getByRole('button', { name: /A g/ }));
  await waitFor(() => expect(f.requests.calls).toHaveLength(count + 1));
});
it.each([{ refresh: false, pane: '진행' }, { refresh: true, pane: '대화' }])('retries a shared Goal error from $pane after refresh=$refresh without SSE and never rereads healthy tab switches', async ({ refresh, pane }) => {
  const f = goalFixture(), user = userEvent.setup(); f.mount();
  if (refresh) {
    await act(async () => f.requests.calls[0].reply(goalReply('A')));
    act(() => f.store.tables({ project: 'A', tables: ['tasks'] }));
  }
  const failed = f.requests.calls.length - 1;
  await act(async () => f.requests.calls[failed].reply({ error: 'temporary failure' }, 500));
  await user.click(screen.getByRole('tab', { name: '대화' }));
  await user.click(screen.getByRole('tab', { name: '진행' }));
  if (pane === '대화') await user.click(screen.getByRole('tab', { name: '대화' }));
  expect(f.requests.calls).toHaveLength(failed + 1);
  const region = pane === '대화' ? chatPane() : screen.getByRole('region', { name: 'Goal 진행' });
  expect(within(region).getByRole('alert').textContent).toContain('temporary failure');
  await user.click(within(region).getByRole('button', { name: '다시 시도' }));
  await waitFor(() => expect(f.requests.calls).toHaveLength(failed + 2));
  expect(f.requests.calls[failed + 1].path).toBe('/api/goal/g?project=A');
  await act(async () => f.requests.calls[failed + 1].reply(goalReply('A')));
  expect(within(region).queryByRole('alert')).toBeNull();
  await user.click(screen.getByRole('tab', { name: '대화' }));
  await user.click(screen.getByRole('tab', { name: '진행' }));
  expect(f.requests.calls).toHaveLength(failed + 2);
});
it('hides the Goal unconfirmed notice during normal and return refreshes and shows it only after a refresh failure until recovery', async () => {
  const f = goalFixture(), user = userEvent.setup(); f.mount();
  await act(async () => f.requests.calls[0].reply(goalReply('A')));
  await user.click(screen.getByRole('tab', { name: '대화' }));
  expect(within(chatPane()).queryByText('일부 자료 미확인')).toBeNull();
  act(() => f.store.tables({ project: 'A', tables: ['tasks'] }));
  expect(f.requests.calls).toHaveLength(2);
  expect(within(chatPane()).getByText('Goal 불러오는 중…')).toBeTruthy();
  expect(within(chatPane()).queryByText('일부 자료 미확인')).toBeNull();
  await act(async () => f.requests.calls[1].reply(goalReply('A')));
  expect(within(chatPane()).queryByText('일부 자료 미확인')).toBeNull();
  act(() => {
    f.store.setVisible(false);
    f.store.tables({ project: 'A', tables: ['goals'] });
  });
  expect(within(chatPane()).queryByText('일부 자료 미확인')).toBeNull();
  act(() => f.store.setVisible(true));
  expect(f.requests.calls).toHaveLength(3);
  expect(within(chatPane()).getByText('Goal 불러오는 중…')).toBeTruthy();
  expect(within(chatPane()).queryByText('일부 자료 미확인')).toBeNull();
  await act(async () => f.requests.calls[2].reply({ error: 'refresh failed' }, 500));
  expect(within(chatPane()).getByRole('alert').textContent).toContain('refresh failed');
  expect(within(chatPane()).getByText('일부 자료 미확인')).toBeTruthy();
  await user.click(within(chatPane()).getByRole('button', { name: '다시 시도' }));
  expect(f.requests.calls).toHaveLength(4);
  expect(within(chatPane()).getByText('일부 자료 미확인')).toBeTruthy();
  await act(async () => f.requests.calls[3].reply(goalReply('A')));
  expect(within(chatPane()).queryByRole('alert')).toBeNull();
  expect(within(chatPane()).queryByText('일부 자료 미확인')).toBeNull();
});
