import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it } from 'vitest';
import { deferred } from '../../data/test-helpers';
import { first, mount, Server } from './test-helpers';

afterEach(() => { window.history.replaceState(null, '', '/'); localStorage.clear(); });

it('defers finished heads until expansion, reuses the rev, refreshes only changed sources and lazily reads even zero-done closed Goals', async () => {
  const user = userEvent.setup(); const { server, store } = mount('/done?project=A');
  await screen.findByText('Alpha Goal');
  expect(server.reads('/api/project-board')).toHaveLength(0);
  expect(server.reads('/api/goal-tasks/')).toHaveLength(0);
  const band = screen.getByRole('button', { name: /끝난 Goal/ });
  await user.click(band); await screen.findByText('AL-3 · Ended Goal');
  expect(server.reads('/api/project-board')).toHaveLength(1);
  const query = new URL(server.reads('/api/project-board')[0], 'http://fixture.test').searchParams;
  expect(query.get('project')).toBe('A'); expect(query.get('finished')).toBe('1');
  expect(server.reads('/api/goal-tasks/')).toHaveLength(0);
  await user.click(band); await user.click(band);
  act(() => { store.rows({ source: 'A', tasks: [{ id: 't', goal: 'g', title: 'open row changed' }] }); store.tables({ project: 'A', tables: ['tasks'] }); });
  expect(server.reads('/api/project-board')).toHaveLength(1);
  server.heads = [...server.heads, { id: 'later', seq: 5, title: 'Later Goal', status: 'done', total: 1, done: 1 }];
  act(() => store.rows({ source: 'A', finished: { rev: 'two', goals: 3 } }));
  await screen.findByText('AL-5 · Later Goal');
  expect(server.reads('/api/project-board')).toHaveLength(2);
  const ended = screen.getByRole('button', { name: 'AL-3 | Ended Goal' });
  await user.click(ended); await screen.findByText('T-1 · Lazy child');
  expect(server.reads('/api/goal-tasks/')).toEqual(['/api/goal-tasks/ended?project=A']);
  expect(server.reads('/api/goal/')).toHaveLength(0);
  await user.click(ended); await user.click(ended);
  await user.click(band); await user.click(band);
  await screen.findByText('T-1 · Lazy child');
  expect(ended.getAttribute('aria-expanded')).toBe('true');
  expect(server.reads('/api/goal-tasks/')).toHaveLength(1);
  const closed = screen.getByRole('button', { name: 'AL-4 | Closed without done Tasks' });
  await user.click(closed);
  const block = closed.closest('li')!;
  await within(block).findByText('T-1 · Lazy child');
  expect(within(block).getByText('막힘')).toBeTruthy();
  const beforeTables = server.reads('/api/goal-tasks/').length;
  act(() => store.tables({ project: 'A', tables: ['events', 'quotas'] }));
  expect(server.reads('/api/goal-tasks/')).toHaveLength(beforeTables);
  act(() => store.tables({ project: 'A', tables: ['task_edges'] }));
  await waitFor(() => expect(server.reads('/api/goal-tasks/')).toHaveLength(beforeTables + 1));
  expect(server.reads('/api/goal-tasks/').at(-1)).toBe('/api/goal-tasks/closed?project=A');
  await user.click(within(block).getByRole('link', { name: 'T-1 · Lazy child' }));
  await within(await screen.findByRole('region', { name: 'Task 상세' })).findByRole('heading', { name: 'A closed/child' });
  expect(new URLSearchParams(location.search).get('from')).toBe('done');
});

it.each([
  ['ended', 'success'], ['closed', 'success'], ['ended', 'failure'], ['closed', 'failure'],
])('keeps expanded %s Goal content and focus across a delayed rev refresh and %s', async (id, outcome) => {
  const user = userEvent.setup(); const { server, store } = mount('/done?project=A');
  await screen.findByText('Alpha Goal');
  await user.click(screen.getByRole('button', { name: /끝난 Goal/ }));
  const title = id === 'ended' ? 'AL-3 | Ended Goal' : 'AL-4 | Closed without done Tasks';
  const toggle = await screen.findByRole('button', { name: title });
  await user.click(toggle);
  const child = await screen.findByRole('link', { name: 'T-1 · Lazy child' });
  act(() => child.focus());
  expect(document.activeElement).toBe(child);
  const heads = deferred<Response>(), tasks = deferred<Response>();
  server.headsGate = heads;
  if (id === 'closed') server.tasksGate = tasks;
  act(() => store.rows({ source: 'A', finished: { rev: 'refresh', goals: 2 } }));
  await waitFor(() => expect(server.reads('/api/project-board')).toHaveLength(2));
  const band = screen.getByRole('region', { name: '끝난 Goal' });
  expect(within(band).getAllByRole('status').length).toBeGreaterThan(0);
  expect(toggle.isConnected).toBe(true);
  expect(toggle.getAttribute('aria-expanded')).toBe('true');
  expect(child.isConnected).toBe(true);
  expect(document.activeElement).toBe(child);
  const updatedHeads = server.heads.map(head => head.id === id ? { ...head, title: 'Revised head' } : head);
  const json = (value: unknown, status = 200) => new Response(JSON.stringify(value), { status });
  await act(async () => heads.resolve(outcome === 'success' ? json({ goals: updatedHeads }) : json({ error: 'heads down' }, 500)));
  if (outcome === 'success') await screen.findByRole('button', { name: /Revised head/ });
  else await screen.findByText(/A: 불러오지 못함/);
  // A closed Goal's Task read is still pending after the head has settled.
  expect(toggle.isConnected).toBe(true);
  expect(toggle.getAttribute('aria-expanded')).toBe('true');
  expect(child.isConnected).toBe(true);
  expect(document.activeElement).toBe(child);
  if (id === 'closed') {
    await waitFor(() => expect(server.reads('/api/goal-tasks/')).toHaveLength(2));
    await act(async () => tasks.resolve(outcome === 'success'
      ? json({ status: 'closed', tasks: [{ ...first, id: 'child', title: 'Revised child', status: 'blocked' }] })
      : json({ error: 'tasks down' }, 500)));
    if (outcome === 'success') await screen.findByRole('link', { name: 'T-1 · Revised child' });
    else await screen.findByText(/tasks down/);
    expect(child.isConnected).toBe(true);
    expect(document.activeElement).toBe(child);
    expect(child.textContent).toContain(outcome === 'success' ? 'Revised child' : 'Lazy child');
  } else {
    expect(server.reads('/api/goal-tasks/')).toHaveLength(1);
  }
});

it('replaces retained heads with a successful empty response instead of reviving removed Goals', async () => {
  const user = userEvent.setup(); const { server, store } = mount('/done?project=A');
  await screen.findByText('Alpha Goal');
  await user.click(screen.getByRole('button', { name: /끝난 Goal/ }));
  const toggle = await screen.findByRole('button', { name: 'AL-3 | Ended Goal' });
  await user.click(toggle); await screen.findByRole('link', { name: 'T-1 · Lazy child' });
  const heads = deferred<Response>(); server.headsGate = heads;
  act(() => store.rows({ source: 'A', finished: { rev: 'empty', goals: 2 } }));
  await waitFor(() => expect(server.reads('/api/project-board')).toHaveLength(2));
  expect(toggle.isConnected).toBe(true);
  await act(async () => heads.resolve(new Response(JSON.stringify({ goals: [] }))));
  await waitFor(() => expect(screen.queryByRole('button', { name: 'AL-3 | Ended Goal' })).toBeNull());
  expect(screen.queryByRole('link', { name: 'T-1 · Lazy child' })).toBeNull();
});

it('shows source head and child errors, ignores unrelated tables, and retries on relevant signals or re-expand', async () => {
  const user = userEvent.setup(); const server = new Server(); server.headFailure = true;
  const { store } = mount('/done?project=A', server); await screen.findByText('Alpha Goal');
  const band = screen.getByRole('button', { name: /끝난 Goal/ }); await user.click(band);
  await screen.findByText(/A: 불러오지 못함/);
  act(() => store.tables({ project: 'A', tables: ['tasks'] }));
  expect(server.reads('/api/project-board')).toHaveLength(1);
  server.headFailure = false; await user.click(band); await user.click(band);
  await screen.findByText('AL-3 · Ended Goal'); expect(server.reads('/api/project-board')).toHaveLength(2);
  server.taskFailure = true;
  const goal = screen.getByRole('button', { name: 'AL-3 | Ended Goal' }); await user.click(goal);
  await screen.findByText(/tasks down/);
  act(() => store.tables({ project: 'A', tables: ['usage'] }));
  expect(server.reads('/api/goal-tasks/')).toHaveLength(1);
  // A relevant signal retries a failed Goal task read, and explicit re-expand also retries.
  act(() => store.tables({ project: 'A', tables: ['tasks'] }));
  await waitFor(() => expect(server.reads('/api/goal-tasks/')).toHaveLength(2));
  server.taskFailure = false; await user.click(goal); await user.click(goal);
  await screen.findByText('T-1 · Lazy child'); expect(server.reads('/api/goal-tasks/')).toHaveLength(3);
  // Once a done Goal's tasks have been received as done, later signals do not re-read them.
  act(() => {
    store.tables({ project: 'A', tables: ['tasks', 'goals'] });
    store.rows({ source: 'A', finished: { rev: 'after-done', goals: 2 } });
  });
  expect(server.reads('/api/goal-tasks/')).toHaveLength(3);
});

it('does not abort an in-flight history Goal task read on signal bursts and runs one follow-up', async () => {
  const user = userEvent.setup(); const server = new Server();
  const { store } = mount('/done?project=A', server); await screen.findByText('Alpha Goal');
  await user.click(screen.getByRole('button', { name: /끝난 Goal/ }));
  const closed = await screen.findByRole('button', { name: 'AL-4 | Closed without done Tasks' });
  const firstRead = deferred<Response>(), secondRead = deferred<Response>();
  server.tasksGate = firstRead;
  await user.click(closed);
  await waitFor(() => expect(server.reads('/api/goal-tasks/')).toHaveLength(1));
  act(() => {
    store.tables({ project: 'A', tables: ['tasks'] });
    store.tables({ project: 'A', tables: ['goals'] });
  });
  expect(server.reads('/api/goal-tasks/')).toHaveLength(1);
  expect(server.taskSignals[0]?.aborted).toBe(false);
  server.tasksGate = secondRead;
  await act(async () => firstRead.resolve(Response.json({
    status: 'closed', tasks: [{ ...first, id: 'child', title: 'First closed child', status: 'blocked' }],
  })));
  expect(await screen.findByRole('link', { name: 'T-1 · First closed child' })).toBeTruthy();
  await waitFor(() => expect(server.reads('/api/goal-tasks/')).toHaveLength(2));
  await act(async () => secondRead.resolve(Response.json({
    status: 'closed', tasks: [{ ...first, id: 'child', title: 'Follow-up closed child', status: 'blocked' }],
  })));
  expect(await screen.findByRole('link', { name: 'T-1 · Follow-up closed child' })).toBeTruthy();
  expect(server.reads('/api/goal-tasks/')).toHaveLength(2);
});
