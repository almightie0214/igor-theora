import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { ToastProvider, ToastStore } from '../../parts/surfaces';
import { CopyBodyButton } from './CopyButton';
import { isCopyableText, localCopyText, streamCopyText, turnCopyText } from './copy';
import { deferred } from './test-helpers';

it('extracts raw turn, local and reply-only stream text without trimming', () => {
  const raw = '  **원문** & <tag>\n\n```go\nx := 1\n```\n  ';
  expect(turnCopyText({ id: 1, text: raw, answer: raw }, 'user')).toBe(raw);
  expect(turnCopyText({ id: 1, text: raw, answer: raw }, 'answer')).toBe(raw);
  for (const kind of ['answer', 'review', 'revise']) {
    expect(turnCopyText({ id: 1, kind, text: 'system text', answer: raw }, 'user')).toBeNull();
    expect(turnCopyText({ id: 1, kind, answer: raw }, 'answer')).toBe(raw);
  }
  expect(turnCopyText({ id: 1, error: 'visible error', answer: 'hidden' }, 'answer')).toBe('visible error');
  for (const kind of ['user', 'answer'] as const) {
    expect(turnCopyText({ id: 1, text: raw, answer: raw, delivery: 'cancelled' }, kind)).toBeNull();
  }
  expect(turnCopyText(undefined, 'user')).toBeNull();
  expect(localCopyText({ key: 'A:7', payload: { text: raw } }, 'A:7')).toBe(raw);
  expect(localCopyText({ key: 'A:7', payload: { text: raw } }, 'B:7')).toBeNull();
  expect(streamCopyText([{ kind: 'commentary', text: raw }])).toBe('');
  expect(streamCopyText([{ kind: 'reply', text: '' }, { kind: 'reply', text: '' }])).toBe('');
  expect(streamCopyText([{ kind: 'reply', text: raw }, { kind: 'commentary', text: 'hidden' }, { kind: 'reply', text: 'next\t ' }]))
    .toBe(`${raw}\n\nnext\t `);
  expect(isCopyableText(' \n\t')).toBe(true);
  expect(isCopyableText('')).toBe(false);
});
it('copies click-time text on Enter and Space, retains focus through updates, and omits empty bodies', async () => {
  const user = userEvent.setup(), copied: string[] = [], store = new ToastStore();
  let text = 'old';
  const ui = () => <ToastProvider store={store}><CopyBodyButton kind="stream" copyId={1} scopeKey="A:7"
    getText={() => text} writeText={async value => { copied.push(value); }} /></ToastProvider>;
  const view = render(ui());
  await user.tab();
  const button = screen.getByRole('button', { name: '복사' });
  expect(document.activeElement).toBe(button);
  text = '  updated **raw**\n ';
  view.rerender(ui());
  expect(document.activeElement).toBe(button);
  await user.keyboard('{Enter}');
  await waitFor(() => expect(store.getSnapshot()[0]?.title).toBe('복사됨'));
  text = 'space'; await user.keyboard(' ');
  expect(copied).toEqual(['  updated **raw**\n ', 'space']);
  text = ''; view.rerender(ui());
  expect(screen.queryByRole('button', { name: '복사' })).toBeNull();
});
it.each(['scope-resolve', 'scope-reject', 'unmount', 'inactive'])(
  'ignores late clipboard outcomes after %s', async mode => {
    const user = userEvent.setup(), pending = deferred<void>(), store = new ToastStore();
    let active = true;
    const ui = (scope: string) => <ToastProvider store={store}><CopyBodyButton kind="answer" copyId={1}
      scopeKey={scope} getText={() => 'text'} isActive={() => active} writeText={() => pending.promise} /></ToastProvider>;
    const view = render(ui('A:7'));
    await user.click(screen.getByRole('button', { name: '복사' }));
    if (mode.startsWith('scope')) { view.rerender(ui('B:7')); view.rerender(ui('A:7')); }
    if (mode === 'unmount') view.unmount();
    if (mode === 'inactive') active = false;
    await act(async () => {
      if (mode === 'scope-reject') pending.reject(new Error('late error')); else pending.resolve();
    });
    expect(store.getSnapshot()).toHaveLength(0);
  },
);
it.each(['missing', 'throw', 'reject'])('reports clipboard %s failures with the localized prefix', async mode => {
  const user = userEvent.setup(), store = new ToastStore();
  const previous = Object.getOwnPropertyDescriptor(navigator, 'clipboard');
  try {
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: undefined });
    const writer = mode === 'missing' ? undefined : () => {
      if (mode === 'throw') throw new Error('denied');
      return Promise.reject(new Error('denied'));
    };
    render(<ToastProvider store={store}><CopyBodyButton kind="user" copyId={1} scopeKey="A:7"
      getText={() => 'text'} writeText={writer} /></ToastProvider>);
    await user.click(screen.getByRole('button', { name: '복사' }));
    await waitFor(() => expect(store.getSnapshot()[0]?.title).toBe(
      `본문을 복사하지 못했습니다 · ${mode === 'missing' ? 'navigator.clipboard.writeText' : 'denied'}`));
    expect(store.getSnapshot()[0]?.kind).toBe('error');
  } finally {
    if (previous) Object.defineProperty(navigator, 'clipboard', previous);
    else Reflect.deleteProperty(navigator, 'clipboard');
  }
});
