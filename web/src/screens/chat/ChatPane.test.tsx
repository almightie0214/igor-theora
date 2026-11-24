import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { readFixture, ready } from '../workspace/test-harness';
import { ChatPane } from './ChatPane';
import { ChatStreamContext } from './LiveResponse';
import { ChatTestStream, streamEvent } from './test-helpers';
import type { ChatRead } from './types';
import { useGoalTasks } from './useGoalTasks';

it('keeps reply candidate identity/copy/focus across detail and SSE updates, separates commentary and provisional from saved content', async () => {
  const f = readFixture(async () => Response.json({})), sources: ChatTestStream[] = [], user = userEvent.setup();
  const create = (path: string) => { const source = new ChatTestStream(path); sources.push(source); return source; };
  const detail = { chat: { id: 7, project: 'B', title: 'Room' }, drafts: [],
    turns: [{
      id: 70, run_id: 700, delivery: 'running', created_at: '2026-01-01T00:00:00Z',
      asks: [{ run: 700, status: 'allow', request: { seq: 1, kind: 'write' as const, tool: 'edit_file', path: 'notes.md', bytes: 10 } }],
    }] };
  const view = (read: ChatRead = ready(detail), active = true) => <><ChatStreamContext value={create}>
    <ChatPane target={{ kind: 'chat', chat: 7, project: 'B' }} chat={detail.chat} detail={read} active={active} attention={false} />
  </ChatStreamContext></>;
  const mounted = render(view(), { wrapper: f.Wrapper });
  const id = { chat: 7, turn: 70, run: 700 };
  expect(sources).toHaveLength(1);
  act(() => sources[0].emit('snapshot', 1, { ...id, items: [streamEvent(1, 'end', '  first\n ')] }));
  const provisional = screen.getByRole('region', { name: '실시간 응답 · 미확정' });
  const candidate = screen.getByText('first'), copy = within(provisional).getByRole('button', { name: '복사' });
  copy.focus();
  act(() => sources[0].emit('update', 3, { ...id, events: [streamEvent(2, 'append', ' next '), streamEvent(3, 'begin', 'commentary only', 'commentary')] }));
  mounted.rerender(view(ready({ ...detail, chat: { ...detail.chat, title: 'Updated title' } })));
  expect(screen.getByText('first next')).toBe(candidate); expect(within(provisional).getByRole('button', { name: '복사' })).toBe(copy);
  expect(document.activeElement).toBe(copy); expect(screen.getByRole('button', { name: /생각 중/ }).textContent).toContain('commentary only');
  await user.click(copy); expect(await navigator.clipboard.readText()).toBe('  first\n  next ');
  expect(provisional.textContent).not.toContain('commentary only');
  expect(screen.getByText(/notes\.md/).compareDocumentPosition(provisional) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  const progressHead = screen.getByRole('button', { name: /생각 중/ });
  await user.click(progressHead); expect(progressHead.getAttribute('aria-expanded')).toBe('true');
  const input = screen.getByRole('textbox') as HTMLTextAreaElement;
  await waitFor(() => expect(input.disabled).toBe(false));
  await user.type(input, 'unsent'); input.focus(); input.setSelectionRange(1, 3); fireEvent.select(input);
  mounted.rerender(view(ready(detail), false)); expect(sources[0].closed).toBe(true);
  sources[0].emit('update', 20, { ...id, events: [streamEvent(20, 'append', 'late')] });
  mounted.rerender(view(ready(detail)));
  expect(sources[1].path).toContain('after=3'); expect(screen.getByRole('textbox')).toBe(input);
  expect([input.value, input.selectionStart, input.selectionEnd]).toEqual(['unsent', 1, 3]);
  act(() => sources[1].emit('terminal', 4, { chat: { id: 7 }, turns: [{ id: 70 }] }));
  expect(within(provisional).queryByRole('button', { name: '복사' })).toBeNull(); expect(screen.queryByText('first next')).toBeNull();
  expect(within(provisional).getByRole('status').textContent).toContain('저장 상태 확인 중');
  mounted.rerender(view({ ...ready(detail), phase: 'error', error: 'saved detail unavailable', fresh: false }));
  expect(screen.getByRole('alert').textContent).toContain('saved detail unavailable');
  mounted.rerender(view(ready({ ...detail, turns: [{ ...detail.turns[0], delivery: 'done', answer: 'Saved answer' }] })));
  expect(screen.getByText('Saved answer')).toBeTruthy(); expect(screen.queryByRole('region', { name: '실시간 응답 · 미확정' })).toBeNull();
  expect(screen.getByRole('button', { name: /동안 작업/ })).toBe(progressHead);
  expect(progressHead.getAttribute('aria-expanded')).toBe('true');
  expect(sources).toHaveLength(2);
});
it('uses graph Task rows for completion and source inbox failure choices without requests, removing dismissed failures but not transcript input', async () => {
  const f = readFixture(), at = '2026-01-01T00:02:00Z', user = userEvent.setup();
  const failure = { kind: 'failure_choice', key: 'failed:7', goal: 'g', task: 't', task_title: 'Task', text: 'gate failure — retry', run: 7, at };
  f.seed('A', { inbox: [{ ...failure, text: 'wrong source' }] });
  f.seed('B', { tasks: [], graph_tasks: [{ id: 'done', goal: 'g', status: 'done', title: 'Merged Task', updated_at: at }],
    inbox: [failure, { ...failure, key: 'other', goal: 'h', text: 'wrong Goal' }] });
  function PaneWithRows() {
    const target = { kind: 'goal' as const, goal: 'g', project: 'B' }, goalTasks = useGoalTasks(target, false);
    return <ChatPane target={target} goalTasks={goalTasks} detail={ready({ chat: { id: 8, project: 'B', title: 'Room', goal: 'g' }, turns: [], drafts: [] })}
      active attention={false} />;
  }
  render(<PaneWithRows />, { wrapper: f.Wrapper });
  expect(screen.getByRole('link', { name: 'gate failure — retry' }).getAttribute('href')).toBe('/task/g/t?source=B');
  expect(screen.getByRole('link', { name: /Merged Task/ })).toBeTruthy();
  expect(screen.queryByText('wrong source')).toBeNull(); expect(screen.queryByText('wrong Goal')).toBeNull();
  const input = screen.getByRole('textbox') as HTMLTextAreaElement;
  await waitFor(() => expect(input.disabled).toBe(false));
  await user.type(input, 'Keep me'); input.focus();
  act(() => f.store.rows({ source: 'B', inbox: [] }));
  expect(screen.queryByRole('link', { name: 'gate failure — retry' })).toBeNull();
  expect(screen.getByRole('textbox')).toBe(input); expect(document.activeElement).toBe(input); expect(input.value).toBe('Keep me');
  expect(f.requests.calls.filter(call => call.path !== '/api/settings')).toHaveLength(0);
});
