import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { WorkspaceScreen } from '../workspace/WorkspaceScreen';
import { screenFixture } from '../workspace/screen-fixture';
import { readFixture } from '../workspace/test-harness';
import { ChatStreamContext } from './LiveResponse';
import { ChatTestStream, streamEvent } from './test-helpers';

beforeEach(() => { localStorage.clear(); history.replaceState({}, '', '/design/8?project=A&source=B'); window.innerWidth = 1000; });
function workspaceFixture() {
  const f = screenFixture(), streams: ChatTestStream[] = [];
  const turn = { id: 70, run_id: 700, delivery: 'running', created_at: '2026-01-01T00:00:00Z' };
  f.details.B.turns = [turn]; f.details.A.turns = [turn];
  const create = (path: string) => { const stream = new ChatTestStream(path); streams.push(stream); return stream; };
  f.mount(<><ChatStreamContext value={create}><WorkspaceScreen /></ChatStreamContext></>);
  return { ...f, streams };
}
it('uses the existing workspace route/detail owner and closes/reconnects on tab, document and same-id source changes', async () => {
  const f = workspaceFixture(), user = userEvent.setup();
  await screen.findByRole('heading', { name: 'B conversation' });
  expect(f.calls.filter(call => call.path.startsWith('/api/design/8')).map(call => call.path)).toEqual(['/api/design/8?project=B']);
  expect(f.streams).toHaveLength(1); expect(f.streams[0].path).toContain('project=B');
  act(() => f.streams[0].emit('snapshot', 5, { chat: 8, turn: 70, run: 700, items: [streamEvent(5, 'end', 'live B')] }));
  await user.click(screen.getByRole('tab', { name: '진행' }));
  expect(f.streams[0].closed).toBe(true);
  const detailReads = () => f.calls.filter(call => call.path.startsWith('/api/design/8'));
  expect(detailReads()).toHaveLength(1);
  await user.click(screen.getByRole('tab', { name: '대화' }));
  expect(f.streams).toHaveLength(2); expect(f.streams[1].path).toContain('after=5');
  act(() => f.store.setVisible(false)); expect(f.streams[1].closed).toBe(true);
  const reads = f.calls.length;
  act(() => f.store.tables({ project: 'B', tables: ['design_turns'] })); expect(f.calls).toHaveLength(reads);
  act(() => f.store.setVisible(true));
  await waitFor(() => expect(detailReads()).toHaveLength(2));
  expect(f.streams).toHaveLength(3); expect(f.streams[2].path).toContain('after=5');
  // A foreign notification refreshes the list, never B's detail or stream.
  act(() => f.store.tables({ project: 'A', tables: ['design_turns'] }));
  await waitFor(() => expect(detailReads()).toHaveLength(2)); expect(f.streams).toHaveLength(3);
  act(() => { history.pushState({}, '', '/design/8?project=B&source=A'); window.dispatchEvent(new PopStateEvent('popstate')); });
  await screen.findByRole('heading', { name: 'A conversation' });
  expect(f.streams[2].closed).toBe(true); expect(f.streams.at(-1)?.path).toContain('project=A');
  expect(f.streams.at(-1)?.path).toContain('after=0');
});
it('phone Back to the list disconnects hidden conversation work, and reselecting returns to the same Goal conversation tab', async () => {
  window.innerWidth = 390;
  const f = workspaceFixture(), user = userEvent.setup();
  await screen.findByRole('heading', { name: 'B conversation' }); expect(f.streams).toHaveLength(1);
  await user.click(screen.getByRole('button', { name: '뒤로' })); expect(f.streams[0].closed).toBe(true);
  const list = screen.getByRole('region', { name: 'Goal 목록' });
  expect(screen.queryByRole('region', { name: '내용' })).toBeNull();
  const opener = within(list).getByRole('button', { name: /A g/ });
  await user.click(opener); // Selecting a Goal defaults to Progress, not an implicit chat switch.
  await screen.findByRole('button', { name: 'A g t' }); expect(f.streams).toHaveLength(1);
  await user.click(screen.getByRole('tab', { name: '대화' }));
  await waitFor(() => expect(f.streams).toHaveLength(2));
  expect(f.streams[1].path).toContain('project=A');
});
it('empty Goal view never creates a conversation', async () => {
  history.replaceState({}, '', '/goal/h?project=A'); window.innerWidth = 1440;
  const f = screenFixture(); f.mount();
  await screen.findByText('이 Goal의 대화가 아직 없습니다. 메시지를 보내면 대화가 시작됩니다.');
  expect(f.writes.calls).toHaveLength(0); expect(f.calls.some(call => call.path.startsWith('/api/design/8'))).toBe(false);
});
it('renders an injected detail transport failure through the approved workspace seat', async () => {
  history.replaceState({}, '', '/design/99?source=B');
  const f = readFixture(async path => path.startsWith('/api/design/99') ? Response.json({ error: 'detail offline' }, { status: 500 })
    : Response.json({ chats: [{ id: 99, project: 'B', title: 'Offline room' }], projects: [{ id: 'A' }, { id: 'B' }] }));
  render(<WorkspaceScreen />, { wrapper: f.SummaryWrapper });
  const pane = await screen.findByRole('region', { name: 'Goal 대화' });
  await within(pane).findByText('detail offline');
});
it('retries a failed /design/read on the next tables-driven detail draw and stays quiet while hidden', async () => {
  history.replaceState({}, '', '/design/8?project=A&source=B');
  let failRead = true;
  const readPosts: { path: string; body: unknown }[] = [];
  const f = readFixture(async (path, init) => {
    const url = String(path);
    if (url.startsWith('/design/read')) {
      readPosts.push({ path: url, body: init?.body ? JSON.parse(String(init.body)) : null });
      return failRead ? Response.json({ error: 'read failed' }, { status: 500 }) : Response.json({ chat: 8, read: 1 });
    }
    if (url.startsWith('/api/design/8')) {
      return Response.json({
        chat: { id: 8, project: 'B', title: 'B room' }, drafts: [],
        turns: [{ id: 70, text: 'q', created_at: '2026-01-01T00:00:00Z', answer: 'a', answered_at: '2026-01-01T00:01:00Z', delivery: 'done', unread: true }],
      });
    }
    return Response.json({ chats: [{ id: 8, project: 'B', title: 'B room' }], projects: [{ id: 'A' }, { id: 'B' }] });
  });
  f.store.setVisible(false);
  render(<WorkspaceScreen />, { wrapper: f.SummaryWrapper });
  expect(readPosts).toEqual([]);
  act(() => f.store.setVisible(true));
  await waitFor(() => expect(readPosts).toEqual([{ path: '/design/read?project=B', body: { chat: 8, turns: [70] } }]));
  failRead = false;
  act(() => f.store.tables({ project: 'B', tables: ['design_turns'] }));
  await waitFor(() => expect(readPosts).toHaveLength(2));
  expect(readPosts[1]).toEqual({ path: '/design/read?project=B', body: { chat: 8, turns: [70] } });
});
