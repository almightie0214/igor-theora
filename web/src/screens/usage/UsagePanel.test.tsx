import { act, fireEvent, screen, within, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it, vi } from 'vitest';
import { mountUsage } from './test-helpers';
import './charts/testData';
import type { WindowMessage } from '../../shell/window-host';
import { deferred } from '../../data/test-helpers';

const user = () => userEvent.setup();
const quotaCalls = (f: ReturnType<typeof mountUsage>, path: string) => f.calls.filter(call => call.url.pathname === path);
async function width(value: number) { await act(async () => { window.innerWidth = value; window.dispatchEvent(new Event('resize')); }); }
afterEach(async () => { vi.useRealTimers(); await width(1440); localStorage.clear(); });

it.each([false, true])('opens the real %s compact sidebar panel only on demand and restores focus on dismissal', async compact => {
  if (compact) localStorage.setItem('shell:sidebar', 'true');
  const f = mountUsage('/tasks'), u = user();
  await act(async () => f.store.tables({ project: 'A', tables: ['quotas'] }));
  expect(quotaCalls(f, '/api/quotas')).toHaveLength(0); expect(quotaCalls(f, '/quota/refresh')).toHaveLength(0);
  const opener = screen.getByRole('button', { name: '사용현황' }); await u.click(opener);
  const panel = await screen.findByRole('dialog', { name: '사용현황' });
  await waitFor(() => expect(quotaCalls(f, '/quota/refresh')).toHaveLength(1));
  expect(panel.textContent).toContain('al***@example.invalid'); expect(panel.textContent).not.toContain('alpha@example.invalid');
  expect(panel.textContent).not.toContain('Disconnected'); expect(panel.textContent).not.toContain('untracked error');
  expect(within(panel).getByRole('button', { name: '2. 계정 2' })).toBeTruthy(); expect(panel.textContent).toContain('123%');
  await u.click(within(panel).getByRole('button', { name: '거부됨' })); expect(panel.textContent).toContain('denied <safe>');
  expect(panel.querySelector('safe')).toBeNull();
  const account = within(panel).getByRole('button', { name: '2. 계정 2' }); account.focus(); await u.keyboard(' ');
  expect(account.getAttribute('aria-pressed')).toBe('true'); expect(localStorage.getItem('quota')).toBe('codex-2');
  await u.keyboard('{Escape}'); await waitFor(() => expect(screen.queryByRole('dialog', { name: '사용현황' })).toBeNull());
  expect(document.activeElement).toBe(opener);
  const count = quotaCalls(f, '/api/quotas').length;
  await act(async () => f.store.tables({ project: 'A', tables: ['quotas'] })); expect(quotaCalls(f, '/api/quotas')).toHaveLength(count);
  await u.click(opener); await screen.findByRole('dialog', { name: '사용현황' });
  expect(quotaCalls(f, '/quota/refresh')).toHaveLength(1);
});
it.each([false, true])('hands the phone %s editing navigation menu to the panel without losing draft or the return target', async editing => {
  await width(390); const f = mountUsage('/tasks'), u = user();
  const input = screen.getByRole('textbox', { name: 'Message' }) as HTMLInputElement;
  if (editing) await u.type(input, 'unsent message');
  const opener = screen.getByRole('button', { name: editing ? '탐색 더 보기' : '더 보기' });
  await u.click(opener); const item = await screen.findByRole('menuitem', { name: '사용현황' });
  item.focus(); await u.keyboard('{Enter}');
  const panel = await screen.findByRole('dialog', { name: '사용현황' });
  expect(screen.queryByRole('menu')).toBeNull(); expect(panel.contains(document.activeElement)).toBe(true);
  await u.keyboard('{Escape}'); await waitFor(() => expect(document.activeElement).toBe(opener));
  expect(input.value).toBe(editing ? 'unsent message' : ''); expect(location.pathname).toBe('/tasks');
  expect(quotaCalls(f, '/quota/refresh')).toHaveLength(1);
});
it('stops reads and timers while hidden, settles observations, and allows a failed refresh to retry', async () => {
  const f = mountUsage('/tasks'), u = user();
  f.state.postStatus = 500;
  await u.click(screen.getByRole('button', { name: '사용현황' }));
  const panel = await screen.findByRole('dialog', { name: '사용현황' });
  expect((await within(panel).findByRole('alert')).textContent).toContain('portal unavailable');
  f.state.postStatus = 200; await u.click(within(panel).getByRole('button', { name: '다시 시도' }));
  await waitFor(() => expect(quotaCalls(f, '/quota/refresh')).toHaveLength(2));
  expect(within(panel).getByText('조회 중…')).toBeTruthy();
  f.state.quotas[0] = { ...f.state.quotas[0], observed_at: new Date(Date.now() + 1000).toISOString() };
  await act(async () => f.store.tables({ project: 'A', tables: ['quotas'] }));
  await waitFor(() => expect(within(panel).queryByText('조회 중…')).toBeNull());
  await act(async () => f.store.setVisible(false));
  const count = quotaCalls(f, '/api/quotas').length;
  await act(async () => f.store.tables({ project: 'B', tables: ['quotas'] })); expect(quotaCalls(f, '/api/quotas')).toHaveLength(count);
  await act(async () => f.store.setVisible(true)); expect(quotaCalls(f, '/api/quotas')).toHaveLength(count + 1);
  await u.keyboard('{Escape}'); await u.click(screen.getByRole('button', { name: '사용현황' }));
  await waitFor(() => expect(quotaCalls(f, '/quota/refresh').length).toBeGreaterThanOrEqual(3));
});
it('times out a pending portal request and leaves no closed-panel reset work', async () => {
  vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout', 'setInterval', 'clearInterval'] });
  const f = mountUsage('/tasks');
  f.state.quotas[0] = { ...f.state.quotas[0], windows: [{ label: '5h', used_percent: 20, resets_at: new Date(Date.now() + 40000).toISOString() }] };
  await act(async () => fireEvent.click(screen.getByRole('button', { name: '사용현황' })));
  const panel = screen.getByRole('dialog', { name: '사용현황' });
  expect(within(panel).getByText('조회 중…')).toBeTruthy();
  await act(async () => vi.advanceTimersByTimeAsync(30001));
  expect(within(panel).getByRole('alert').textContent).toContain('조회 시간 초과');
  fireEvent.keyDown(panel, { key: 'Escape' });
  const count = quotaCalls(f, '/quota/refresh').length;
  await act(async () => vi.advanceTimersByTimeAsync(60000));
  expect(quotaCalls(f, '/quota/refresh')).toHaveLength(count);
});
it('keeps usage available in a host-confirmed titlebar window', async () => {
  const descriptor = Object.getOwnPropertyDescriptor(window, 'chrome');
  const listeners = new Set<(event: WindowMessage) => void>();
  Object.defineProperty(window, 'chrome', { configurable: true, value: { webview: {
    postMessage() {}, addEventListener: (_: string, listener: (event: WindowMessage) => void) => listeners.add(listener),
    removeEventListener: (_: string, listener: (event: WindowMessage) => void) => listeners.delete(listener),
  } } });
  try {
    const f = mountUsage('/tasks'); await act(async () => listeners.forEach(listener => listener({ data: 'restored' })));
    expect(screen.getByRole('button', { name: '최소화' })).toBeTruthy();
    await user().click(screen.getByRole('button', { name: '사용현황' }));
    expect(await screen.findByRole('dialog', { name: '사용현황' })).toBeTruthy();
    f.unmount();
  } finally { if (descriptor) Object.defineProperty(window, 'chrome', descriptor); else Reflect.deleteProperty(window, 'chrome'); }
});
it('distinguishes a first loading/failing quota read from a confirmed empty account list in the Shell summary', async () => {
  const f = mountUsage('/tasks'), u = user(), held = deferred<Response>();
  f.state.quotaReply = held.promise; f.state.quotas = [];
  const opener = screen.getByRole('button', { name: '사용현황' });
  await u.click(opener); await screen.findByRole('dialog', { name: '사용현황' });
  expect(opener.textContent).toContain('조회 중'); expect(opener.textContent).not.toContain('연결된 계정 없음');
  await act(async () => held.resolve(Response.json({ error: 'first quota read failed' }, { status: 500 })));
  expect(screen.getByRole('alert').textContent).toContain('first quota read failed');
  await u.keyboard('{Escape}');
  expect(opener.textContent).toContain('미확인'); expect(opener.textContent).toContain('조회 실패'); expect(opener.textContent).toContain('관측 없음');
  expect(opener.textContent).not.toContain('연결된 계정 없음');
  f.state.quotaReply = null;
  await u.click(opener); await screen.findByRole('link', { name: '계정 연결 설정' });
  await u.keyboard('{Escape}'); expect(opener.textContent).toContain('연결된 계정 없음'); expect(opener.textContent).not.toContain('조회 실패');
});
it.each(['transport', 'provider', 'provider-unobserved', 'refresh'])('retains observed quota values and their timestamp after %s failure, including the closed Shell summary', async failure => {
  const f = mountUsage('/tasks'), u = user();
  f.state.quotas = [f.state.quotas[0]];
  const opener = screen.getByRole('button', { name: '사용현황' });
  await u.click(opener); let panel = await screen.findByRole('dialog', { name: '사용현황' });
  await within(panel).findByText('123%');
  if (failure === 'transport') f.state.quotaStatus = 500;
  else if (failure.startsWith('provider')) f.state.quotas[0] = { ...f.state.quotas[0], error: 'provider failed', observed_at: failure === 'provider' ? f.state.quotas[0].observed_at : '' };
  else {
    f.state.quotas[0] = { ...f.state.quotas[0], observed_at: new Date(Date.now()).toISOString() };
    await act(async () => f.store.tables({ project: 'A', tables: ['quotas'] }));
    await u.keyboard('{Escape}'); f.state.postStatus = 500; await u.click(opener);
    panel = await screen.findByRole('dialog', { name: '사용현황' });
  }
  await act(async () => f.store.tables({ project: 'A', tables: ['quotas'] }));
  const observed = failure !== 'provider-unobserved';
  await waitFor(() => expect(panel.textContent).toContain(observed ? '마지막 확인' : '관측 없음'));
  expect(panel.textContent).toContain('123%');
  const observation = panel.querySelector<HTMLDetailsElement>('.usage-panel-account details')!;
  expect(observation.querySelector('time')?.dateTime).toBe(observed ? new Date(f.state.quotas[0].observed_at).toISOString() : undefined);
  await u.keyboard('{Escape}');
  expect(opener.textContent).toContain('123%'); expect(opener.textContent).toContain('조회 실패'); expect(opener.textContent).toContain(observed ? '마지막 확인' : '관측 없음');
  expect(screen.getByRole('button', { name: '사용현황', description: /조회 실패/ })).toBe(opener);
});
it('shows disconnected empty state and suppresses external refresh with a stopped engine', async () => {
  const f = mountUsage('/tasks'); f.state.quotas = [];
  await act(async () => f.store.rows({ source: 'A', engine: { state: 'stopped' } }));
  await user().click(screen.getByRole('button', { name: '사용현황' }));
  const panel = await screen.findByRole('dialog', { name: '사용현황' });
  expect(await within(panel).findByRole('link', { name: '계정 연결 설정' })).toBeTruthy();
  expect(within(panel).getByText('엔진 정지')).toBeTruthy(); expect(quotaCalls(f, '/quota/refresh')).toHaveLength(0);
});
it('keeps a newer pending refresh intact when an earlier /quota/refresh POST fails late', async () => {
  vi.useFakeTimers({ toFake: ['Date'] });
  const baseTime = Date.parse('2026-06-01T00:00:00Z');
  vi.setSystemTime(baseTime);
  const f = mountUsage('/tasks'), u = user();
  const firstPost = deferred<Response>(), secondPost = deferred<Response>();
  f.state.postReply = firstPost.promise;
  await u.click(screen.getByRole('button', { name: '사용현황' }));
  const panel = await screen.findByRole('dialog', { name: '사용현황' });
  await waitFor(() => expect(quotaCalls(f, '/quota/refresh')).toHaveLength(1));
  expect(within(panel).getByText('조회 중…')).toBeTruthy();

  // Settle the first refresh within the same millisecond (no tracked accounts), restore accounts, close, and reopen.
  const original = f.state.quotas;
  f.state.quotas = [];
  await act(async () => f.store.tables({ project: 'A', tables: ['quotas'] }));
  await waitFor(() => expect(within(panel).queryByText('조회 중…')).toBeNull());
  f.state.quotas = original;
  await act(async () => f.store.tables({ project: 'A', tables: ['quotas'] }));
  await u.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '사용현황' })).toBeNull());

  f.state.postReply = secondPost.promise;
  await u.click(screen.getByRole('button', { name: '사용현황' }));
  const reopened = await screen.findByRole('dialog', { name: '사용현황' });
  await waitFor(() => expect(quotaCalls(f, '/quota/refresh')).toHaveLength(2));
  expect(within(reopened).getByText('조회 중…')).toBeTruthy();

  // Late failure of the first POST must not clear the same-millisecond newer pending refresh or show stale error.
  await act(async () => firstPost.resolve(Response.json({ error: 'stale failure' }, { status: 500 })));
  expect(within(reopened).getByText('조회 중…')).toBeTruthy();
  expect(within(reopened).queryByRole('alert')).toBeNull();

  await act(async () => secondPost.resolve(Response.json({})));
});
