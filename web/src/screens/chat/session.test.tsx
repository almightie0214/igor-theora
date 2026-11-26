import { useState } from 'react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { Button, MultilineInput } from '../../parts/controls';
import { readFixture, ready } from '../workspace/test-harness';
import type { Target } from '../workspace/navigation';
import type { ChatSummary } from '../workspace/types';
import { ChatPane } from './ChatPane';
import { ChatSessionContext, useChatSession, useSession } from './session';
import type { ChatRead } from './types';

function TestCompose() {
  const session = useChatSession(), [text, setText] = useState('first message'), [error, setError] = useState('');
  const [accepted, setAccepted] = useState(0);
  return <><MultilineInput label="Compose" value={text} onChange={setText} error={error} />
    <Button onPress={() => { void session.send({ text, request_id: 'fixed-request' }).then(reply => {
      setAccepted(reply.chat); setText('');
    }, error => setError(String(error.message))); }}>Send</Button><output>{accepted || ''}</output></>;
}
function SessionHost({ target, chat, detail = { phase: 'unread', fresh: false }, onChatBound }: {
  target?: Target; chat?: ChatSummary; detail?: ChatRead; onChatBound?: (target: Target, chatId: number) => void;
}) {
  const session = useSession(target, detail, true, detail.data?.chat.id ?? chat?.id, onChatBound);
  return <ChatSessionContext value={session}><TestCompose /></ChatSessionContext>;
}
beforeEach(() => { history.replaceState({}, '', '/design?project=A&source=B'); });
it.each([
  { target: { kind: 'goal', goal: 'g', project: 'B' } as Target, chat: undefined, destination: { goal: 'g' } },
  { target: { kind: 'goal', goal: 'g', project: 'B' } as Target, chat: { id: 8, project: 'B', title: 'Goal room' }, destination: { chat: 8 } },
  { target: { kind: 'chat', chat: 8, project: 'B' } as Target, chat: undefined, destination: { chat: 8 } },
  { target: { kind: 'new', project: 'B' } as Target, chat: undefined, destination: {} },
])('uses the pane composer contract for $destination, one write and its effective source', async ({ target, chat, destination }) => {
  const f = readFixture(), bound: { target: Target; chatId: number }[] = [];
  if (target.kind === 'goal') history.replaceState({}, '', '/goal/g?project=A&source=B');
  render(<SessionHost target={target} chat={chat} onChatBound={(forTarget, chatId) => bound.push({ target: forTarget, chatId })} />, { wrapper: f.Wrapper });
  expect(f.requests.calls).toHaveLength(0);
  await userEvent.setup().click(screen.getByRole('button', { name: 'Send' }));
  expect(f.requests.calls).toHaveLength(1);
  const request = f.requests.calls[0];
  expect(request.path).toBe('/design/send?project=B'); expect(request.init.method).toBe('POST');
  expect(JSON.parse(String(request.init.body))).toEqual({ text: 'first message', request_id: 'fixed-request', ...destination });
  await act(async () => request.reply({ chat: 9, turn: 10 }));
  await waitFor(() => expect(screen.getByText('9')).toBeTruthy());
  if (target.kind === 'goal') {
    expect(location.pathname).toBe('/goal/g');
    expect(bound).toEqual([{ target, chatId: 9 }]);
  } else {
    expect(location.pathname).toBe('/design/9');
    expect(bound).toEqual([]);
  }
  expect(location.search).toBe('?project=A&source=B');
  expect((screen.getByRole('textbox') as HTMLTextAreaElement).value).toBe('');
  expect(f.requests.calls).toHaveLength(1);
});
it.each([400, 503])('returns a %i failure to the composer without accepting, navigating or discarding its input/request id', async status => {
  const f = readFixture(), before = location.href;
  render(<SessionHost target={{ kind: 'goal', goal: 'g', project: 'B' }} />, { wrapper: f.Wrapper });
  const user = userEvent.setup(); await user.click(screen.getByRole('button', { name: 'Send' }));
  await act(async () => f.requests.calls[0].reply({ error: 'send rejected' }, status));
  await screen.findByText('send rejected'); expect(location.href).toBe(before);
  expect((screen.getByRole('textbox') as HTMLTextAreaElement).value).toBe('first message');
  await user.click(screen.getByRole('button', { name: 'Send' }));
  expect(f.requests.calls).toHaveLength(2);
  expect(f.requests.calls[1].init.body).toBe(f.requests.calls[0].init.body);
});
it('keeps input DOM/selection through detail updates, passes loading/error and ignores a departed targets late acceptance', async () => {
  const f = readFixture(async path => path === '/api/settings' ? Response.json({}) : f.requests.fetch(path, {})), target: Target = { kind: 'goal', goal: 'g', project: 'B' };
  const view = (target: Target, chat?: ChatSummary) => <ChatPane target={target} chat={chat} active attention={false}
    detail={chat ? { ...ready({ chat, turns: [], drafts: [] }), phase: 'stale', fresh: false, error: 'detail unavailable' } : { phase: 'loading', fresh: false }} />;
  const mounted = render(view(target), { wrapper: f.Wrapper }), user = userEvent.setup();
  expect(screen.getByText('불러오는 중…').getAttribute('role')).toBe('status');
  const input = screen.getByRole('textbox') as HTMLTextAreaElement;
  await waitFor(() => expect(input.disabled).toBe(false));
  await user.type(input, 'first message');
  input.focus(); input.setSelectionRange(1, 4, 'backward'); fireEvent.select(input);
  mounted.rerender(view(target, { id: 8, project: 'B', title: 'Updated room' }));
  expect(screen.getByRole('textbox')).toBe(input); expect(document.activeElement).toBe(input);
  expect([input.selectionStart, input.selectionEnd, input.selectionDirection]).toEqual([1, 4, 'backward']);
  expect(screen.getByRole('alert').textContent).toContain('detail unavailable');
  const sessionFixture = readFixture();
  const host = render(<SessionHost target={target} />, { wrapper: sessionFixture.Wrapper });
  await user.click(screen.getByRole('button', { name: 'Send' }));
  host.rerender(<SessionHost target={{ kind: 'chat', chat: 8, project: 'A' }} />);
  const before = location.href;
  await act(async () => sessionFixture.requests.calls[0].reply({ chat: 9, turn: 10 }));
  expect(location.href).toBe(before);
});
