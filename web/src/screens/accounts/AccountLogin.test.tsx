import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { deferred } from '../../data/test-helpers';
import { mount } from './test-helpers';

it('completes OAuth by returned sequence, including a server completion before POST delivery and later logins', async () => {
  const f = await mount(), user = userEvent.setup(), held = deferred<Response>();
  const descriptor = Object.getOwnPropertyDescriptor(window, 'open');
  const popup = { opener: {}, location: { href: '' }, close: () => {} };
  Object.defineProperty(window, 'open', { configurable: true, value: () => popup });
  try {
    f.state.post = held.promise;
    const row = screen.getByRole('row', { name: /Codex user/ });
    const before = f.calls.length;
    await user.click(within(row).getByRole('button', { name: '다시 로그인' }));
    await user.click(within(screen.getByRole('row', { name: /Claude first/ })).getByRole('button', { name: '다시 로그인' }));
    expect(f.posts()).toHaveLength(1);
    expect(f.calls.slice(before).map(call => call.method)).toEqual(['POST']);
    // An independent login signal has already delivered completion, with the same account key.
    f.state.data = { ...f.state.data, login: { seq: 7, active: false } };
    await act(async () => { await f.controller.refresh(true); });
    await act(async () => held.resolve(Response.json({ seq: 7, url: 'https://example.test/login', code: '1234' })));
    expect(popup.location.href).toBe('https://example.test/login');
    f.state.post = null;
    await user.click(within(row).getByRole('button', { name: '다시 로그인' }));
    expect(f.posts()).toHaveLength(2);
    // A later external login cannot resurrect the already completed local request.
    f.state.data = { ...f.state.data, login: { seq: 9, active: true } };
    await act(async () => { await f.controller.refresh(true); });
    await user.click(within(row).getByRole('button', { name: '다시 로그인' }));
    expect(f.posts()).toHaveLength(3);
  } finally {
    if (descriptor) Object.defineProperty(window, 'open', descriptor); else Reflect.deleteProperty(window, 'open');
  }
});

it('shows a device code even when its popup opens, and closes a blank popup without a URL', async () => {
  const f = await mount(), user = userEvent.setup(); let closed = 0;
  const descriptor = Object.getOwnPropertyDescriptor(window, 'open');
  const popup = { opener: {}, location: { href: '' }, close: () => { closed++; } };
  Object.defineProperty(window, 'open', { configurable: true, value: () => popup });
  try {
    f.state.post = Promise.resolve(Response.json({ seq: 7, url: 'https://example.test/login', code: 'abcd' }));
    await user.click(within(screen.getByRole('row', { name: /Codex user/ })).getByRole('button', { name: '다시 로그인' }));
    expect(screen.getByText(/abcd/)).toBeTruthy();
    f.state.data = { ...f.state.data, login: { seq: 7, active: false } };
    await act(async () => { await f.controller.refresh(true); });
    f.state.post = Promise.resolve(Response.json({ seq: 8, code: 'efgh' }));
    await user.click(within(screen.getByRole('row', { name: /Codex user/ })).getByRole('button', { name: '다시 로그인' }));
    expect(screen.getByText(/efgh/)).toBeTruthy(); expect(closed).toBe(1);
  } finally { if (descriptor) Object.defineProperty(window, 'open', descriptor); else Reflect.deleteProperty(window, 'open'); }
});

it('retains per-key portal pending through old reads, settles failure and permits a second portal attempt', async () => {
  const f = await mount(), user = userEvent.setup();
  const row = screen.getByRole('row', { name: /Claude second/ });
  const before = f.calls.length;
  await user.click(within(row).getByRole('button', { name: '다시 로그인' }));
  expect(f.calls.slice(before).map(call => call.path)).toEqual(['/provider/portal']);
  expect(within(row).getByText('브라우저에서 로그인 중…')).toBeTruthy();
  await act(async () => { await f.controller.refresh(true); });
  expect(within(row).getByText('브라우저에서 로그인 중…')).toBeTruthy();
  f.state.data = { ...f.state.data, portal_logins: { 'claude-2': { error: 'browser closed' } } };
  await act(async () => { await f.controller.refresh(true); });
  await waitFor(() => expect(within(row).queryByText('브라우저에서 로그인 중…')).toBeNull());
  expect(within(row).getByText('browser closed')).toBeTruthy();
  await user.click(within(row).getByRole('button', { name: '다시 로그인' }));
  expect(f.posts().filter(post => post.path === '/provider/portal')).toHaveLength(2);
});
