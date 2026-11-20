import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { ChatTranscript } from '../turns';
import { timeline } from '../timeline';
import { composeFixture, deferred } from './test-helpers';

it.each([false, true])('isolates late queued attachment edit preparation after source switch, failure=%s', async failed => {
  const held = deferred<Response>(), arrived = deferred<void>();
  const f = composeFixture(async path => {
    if (path.startsWith('/api/design/attachment')) { arrived.resolve(); return held.promise; }
    return Response.json({ roles: {}, models: {} });
  });
  const detail = { ...f.props.detail.data!, turns: [{ id: 8, delivery: 'queued', text: 'old queue', edit_version: 4,
    attachments: [{ id: 3, name: 'note.txt', mime: 'text/plain', size: 3 }] }] };
  const mounted = f.mount({ detail: { phase: 'ready', fresh: true, data: detail } }), user = userEvent.setup();
  const input = () => screen.getByRole('textbox', { name: '메시지 (32 KiB)' }) as HTMLTextAreaElement;
  await waitFor(() => expect(input().disabled).toBe(false)); await user.click(screen.getByRole('button', { name: '수정' })); await arrived.promise;
  mounted.update({ target: { kind: 'chat', project: 'A', chat: 7 }, detail: { phase: 'ready', fresh: true, data: { ...f.props.detail.data!, chat: { id: 7, project: 'A', title: 'Other' } } } });
  await waitFor(() => expect(input().disabled).toBe(false)); await user.type(input(), 'other draft');
  await act(async () => held.resolve(failed ? Response.json({ error: 'attachment failed' }, { status: 500 }) : new Response('old bytes')));
  expect(input().value).toBe('other draft'); expect(screen.queryByText('attachment failed')).toBeNull(); expect(f.writes()).toHaveLength(0);
  mounted.update({ target: f.props.target, detail: { phase: 'ready', fresh: true, data: detail } });
  await waitFor(() => expect((screen.getByRole('button', { name: '수정' }) as HTMLButtonElement).disabled).toBe(false));
  expect(input().value).toBe('');
  if (failed) expect(input().getAttribute('aria-invalid')).toBe('true');
});
it('preserves whole-action callback priority over edit-only callback and default commands', async () => {
  const f = composeFixture(), edits: number[] = [], actions: string[] = [], user = userEvent.setup();
  const turns = [{ id: 8, delivery: 'queued', text: 'queue', edit_version: 2 }];
  // The transport context is real, but both callbacks are ordinary counters rather than framework spies.
  const view = (busy = false, chat = 7) => <ChatTranscript items={timeline(turns, [])} turns={turns} chat={{ id: chat, project: 'B', title: 'Room' }}
    project="B" active={false} queueBusy={busy} onQueueEdit={turn => edits.push(turn.id)} onQueueAction={(turn, action) => actions.push(`${turn.id}:${action}`)} />;
  const mounted = render(view(), { wrapper: ({ children }) => <f.Wrapper>{children}</f.Wrapper> });
  await user.click(screen.getByRole('button', { name: '수정' })); await user.click(screen.getByRole('button', { name: '지금 보내기' }));
  expect(actions).toEqual(['8:edit', '8:toggle']); expect(edits).toEqual([]); expect(f.writes()).toHaveLength(0);
  mounted.rerender(view(true)); await user.click(screen.getByRole('button', { name: '수정' })); expect(actions).toHaveLength(2);
});
