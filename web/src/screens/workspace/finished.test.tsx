import { act, renderHook, waitFor } from '@testing-library/react';
import { expect, it } from 'vitest';
import { useWorkspaceFinishedReads } from './finished';
import { workspaceModel } from './model';
import { modelInput, readFixture, ready } from './test-harness';

it('returns known recent activity separately from missing times, out-of-page heads and closed Goals without done Tasks', () => {
  const input = modelInput();
  const goals = Array.from({ length: 8 }, (_, i) => ({ id: `g${i}`, status: i === 7 ? 'closed' : 'done', done: 1, total: 1 }));
  goals.push({ id: 'outside', status: 'done', done: 1, total: 1 }, { id: 'no-tasks', status: 'closed', done: 0, total: 0 });
  input.finished = { A: { heads: ready({ goals }), history: ready({ projects: [{ id: 'A' }], page: 1, total: 64,
    groups: goals.slice(0, 8).map((goal, i) => ({ project: 'A', goal: goal.id, activity_at: i === 6 ? '' : `2026-11-${10 + i}T00:00:00Z`,
      completed_at: goal.status === 'closed' ? '' : `2026-11-${10 + i}T00:00:00Z` })) }) },
  B: { heads: ready({ goals: [] }), history: { phase: 'error', fresh: false, error: 'offline' } } };
  const result = workspaceModel(input);
  expect(result.recent.map(item => item.goal?.id)).toEqual(['g7', 'g5', 'g4', 'g3', 'g2', 'g1', 'g0']);
  expect(result.recent[0]).toMatchObject({ status: 'closed', activityAt: '2026-11-17T00:00:00Z' });
  expect(result.recent[0].completedAt).toBeUndefined();
  expect(result.unknownRecent.map(item => item.goal?.id)).toEqual(['g6', 'outside', 'no-tasks']);
  expect(result.history).toEqual({ href: '/done', ranges: [{ project: 'A', page: 1, total: 64, hasMore: true, fresh: true },
    { project: 'B', fresh: false }] });
  expect(workspaceModel({ ...input, project: 'A' }).history.href).toBe('/done?project=A');
});

it('uses activity_at only, not Goal edit/closed time or a made-up epoch', () => {
  const input = modelInput();
  input.finished = { A: { heads: ready({ goals: [{ id: 'g', status: 'closed', updated_at: '2026-12-01T00:00:00Z', closed_at: '2026-12-02T00:00:00Z' }] }),
    history: ready({ groups: [{ project: 'A', goal: 'g', activity_at: '0001-01-01T00:00:00Z' }], projects: [], page: 1, total: 1 }) } };
  const result = workspaceModel(input);
  expect(result.recent).toHaveLength(0); expect(result.unknownRecent).toHaveLength(1);
  expect(result.unknownRecent[0].activityAt).toBeUndefined();
});

it('reads bounded heads/history independently, preserves successful heads on partial failure and skips known zero', async () => {
  const f = readFixture(); f.seed('A', { finished: { rev: 'one', goals: 2 } });
  const hook = renderHook(() => useWorkspaceFinishedReads([{ id: 'A' }, { id: 'B' }]), { wrapper: f.Wrapper });
  expect(f.requests.calls.map(call => call.path)).toEqual(['/api/project-board?finished=1&project=A',
    '/api/project-done?view=goals&sort=completed&dir=desc&page=1&project=A']);
  await act(async () => {
    f.requests.calls[0].reply({ goals: [{ id: 'closed', status: 'closed' }, { id: 'done', status: 'done' }] });
    f.requests.calls[1].reply({ groups: [{ project: 'A', goal: 'closed', activity_at: '2026-11-17T00:00:00Z' }], page: 1, total: 1, projects: [{ id: 'A' }] });
  });
  expect(hook.result.current.active.A.heads.fresh).toBe(true);
  expect(hook.result.current.active.A.history.fresh).toBe(true);
  expect(hook.result.current.active.B).toMatchObject({ heads: { fresh: true, data: { goals: [] } }, history: { fresh: true, data: { total: 0 } } });
  act(() => f.store.tables({ project: 'A', tables: ['tasks'] }));
  expect(f.requests.calls).toHaveLength(3); expect(f.requests.calls[2].path).toContain('/api/project-done?');
  await act(async () => f.requests.calls[2].reply({ groups: [], page: 1, total: 0, partial: true, projects: [{ id: 'A', error: 'read failed' }] }));
  expect(hook.result.current.active.A.history).toMatchObject({ phase: 'error', fresh: false, error: 'read failed',
    data: { groups: [{ project: 'A', goal: 'closed', activity_at: '2026-11-17T00:00:00Z' }] } });
  expect(hook.result.current.active.A.heads.fresh).toBe(true);
  act(() => f.store.tables({ project: 'A', tables: ['runs', 'events'] }));
  expect(f.requests.calls).toHaveLength(3);
  act(() => f.store.tables({ project: 'B', tables: ['projects'] }));
  expect(f.requests.calls).toHaveLength(4);
  expect(f.requests.calls[3].path).toContain('/api/project-done?');
  await act(async () => f.requests.calls[3].reply({ groups: [{ project: 'A', goal: 'closed', activity_at: '2026-11-17T00:00:00Z' }], page: 1, total: 1, projects: [{ id: 'A' }] }));
  expect(hook.result.current.active.A.history).toMatchObject({ phase: 'ready', fresh: true });
  act(() => f.store.rows({ source: 'A', finished: { rev: 'two', goals: 3 } }));
  expect(f.requests.calls).toHaveLength(6);
  hook.unmount(); expect(f.requests.calls[4].init.signal?.aborted).toBe(true); expect(f.requests.calls[5].init.signal?.aborted).toBe(true);
});

it('cancels project switch and hiding, rejects late replies, and distinguishes initial, empty, refresh and failure', async () => {
  const f = readFixture(); f.seed('A', { finished: { rev: 'one', goals: 1 } }); f.seed('B', { finished: { rev: 'one', goals: 1 } });
  const hook = renderHook(({ project }) => useWorkspaceFinishedReads([{ id: project }]), { wrapper: f.Wrapper, initialProps: { project: 'A' } });
  expect(hook.result.current.active.A.heads).toMatchObject({ phase: 'loading', fresh: false });
  hook.rerender({ project: 'B' }); expect(f.requests.calls[0].init.signal?.aborted).toBe(true);
  await act(async () => { f.requests.calls[0].reply({ goals: [{ id: 'old' }] }); f.requests.calls[2].reply({ goals: [] }); });
  expect(hook.result.current.active.A).toBeUndefined(); expect(hook.result.current.active.B.heads).toMatchObject({ phase: 'ready', fresh: true, data: { goals: [] } });
  act(() => f.store.rows({ source: 'B', finished: { rev: 'two', goals: 1 } }));
  expect(hook.result.current.active.B.heads).toMatchObject({ phase: 'refreshing', fresh: false, data: { goals: [] } });
  // In-flight history read for B is not aborted by a signal change; hiding aborts both.
  expect(f.requests.calls[3].init.signal?.aborted).toBe(false);
  expect(f.requests.calls).toHaveLength(5);
  act(() => f.store.setVisible(false));
  expect(f.requests.calls.slice(3).every(call => call.init.signal?.aborted)).toBe(true);
  await act(async () => f.requests.calls[4].reply({ goals: [{ id: 'late' }] }));
  expect(hook.result.current.active.B.heads).toMatchObject({ phase: 'stale', fresh: false, data: { goals: [] } });
  act(() => f.store.setVisible(true));
  const resumedHeads = f.requests.calls.filter(call => call.path.startsWith('/api/project-board')).at(-1)!;
  await act(async () => resumedHeads.reply({ error: 'disk' }, 500));
  await waitFor(() => expect(hook.result.current.active.B.heads.phase).toBe('error'));
  expect(hook.result.current.active.B.heads).toMatchObject({ fresh: false, data: { goals: [] }, error: 'disk' });
});

it('omits finished reads for sources without a snapshot or with a registry error until base arrives', () => {
  const f = readFixture();
  const hook = renderHook(() => useWorkspaceFinishedReads([{ id: 'A' }, { id: 'C' }, { id: 'D', error: 'unreadable' }]), { wrapper: f.Wrapper });
  expect(f.requests.calls).toHaveLength(0);
  expect(hook.result.current.active.A).toMatchObject({ heads: { phase: 'ready', fresh: true }, history: { phase: 'ready', fresh: true } });
  expect(hook.result.current.active.C).toBeUndefined();
  expect(hook.result.current.active.D).toBeUndefined();
  act(() => f.seed('C', { finished: { rev: 'empty', goals: 0 } }));
  expect(hook.result.current.active.C).toMatchObject({ heads: { phase: 'ready', fresh: true, data: { goals: [] } }, history: { phase: 'ready', fresh: true, data: { total: 0 } } });
  expect(hook.result.current.active.D).toBeUndefined();
});
