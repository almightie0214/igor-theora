import { act, fireEvent, screen, within, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it, vi } from 'vitest';
import { deferred } from '../../data/test-helpers';
import { mountUsagePanel, quotaRows } from './test-helpers';
import { providerLines, usageSummary } from './UsagePanel';
import type { QuotaAccount } from './UsagePanel';
import './charts/testData';

const user = () => userEvent.setup();
const quotaCalls = (f: ReturnType<typeof mountUsagePanel>, path: string) => f.calls.filter(call => call.url.pathname === path);
const menuTrigger = () => within(screen.getByRole('navigation', { name: '탐색' }))
  .getByRole('button', { name: /^(?:엔진 실행 중|엔진 꺼짐)/ });
const triggerLabel = (button: HTMLElement) => button.getAttribute('aria-label') ?? '';
const menuOf = (opener: HTMLElement) => document.getElementById(opener.getAttribute('aria-controls') ?? '') as HTMLElement;
const usageGroup = (opener = menuTrigger()) => within(menuOf(opener)).getByRole('group', { name: '사용현황' });
async function openMenu(u: ReturnType<typeof user>, opener = menuTrigger()) {
  await u.click(opener);
  await waitFor(() => expect(opener.getAttribute('aria-expanded')).toBe('true'));
  return usageGroup(opener);
}
const isOpen = (opener = menuTrigger()) => opener.getAttribute('aria-expanded') === 'true';
// happy-dom has no hit testing, so rows are activated the way the keyboard does it: a synthesized click.
const press = (row: HTMLElement) => act(() => { fireEvent.click(row); });
const now = Date.parse('2026-06-01T00:00:00Z');
const providers = [{ id: 'codex', name: 'Codex' }, { id: 'claude', name: 'Claude' }, { id: 'coral', name: 'Coral' }];
const quota = (provider: string, rank: number, extra: Partial<QuotaAccount> = {}): QuotaAccount =>
  ({ key: `${provider}-${rank}`, rank, provider, connected: true, state: 'active', observed_at: '2026-05-31T00:00:00Z', ...extra });

afterEach(() => { vi.useRealTimers(); localStorage.clear(); });

it('builds one line per provider from the active (else first) account: tightest window, balance, or no limit info', () => {
  const soon = '2026-06-01T05:00:00Z';
  const lines = providerLines([
    quota('codex', 2, { state: 'exhausted', windows: [{ label: '5h', used_percent: 99, resets_at: soon }] }),
    quota('codex', 1, { windows: [{ label: '5h', used_percent: 12, resets_at: soon }, { label: '1w', used_percent: 37.4, resets_at: soon }] }),
    quota('claude', 2, { state: 'rejected' }),
    quota('claude', 1, { state: 'rejected', windows: [] }),
    quota('coral', 1, { kind: 'api_key', credits: '34.14', error: 'quota unavailable' }),
  ], providers, now);
  expect(lines.map(({ label, value, percent }) => [label, value, percent])).toEqual([
    ['Codex · 1w', expect.stringMatching(/^37% · /), 37.4],
    ['Claude', '한도 정보 없음', undefined],
    ['Coral · 잔액', '34.14', undefined],
  ]);
  expect(lines[2].issue).toBe('조회 실패 · quota unavailable');
  expect(usageSummary(lines, { known: true, busy: false })).toBe('Codex 37% · 조회 실패');
  expect(usageSummary(lines.slice(0, 2), { known: true, busy: true })).toBe('Codex 37% · 조회 중');
  expect(usageSummary([], { known: false, busy: false, error: 'boom' })).toBe('조회 실패');
  expect(usageSummary(lines.slice(1, 2), { known: true, busy: false })).toBe('');
});

it.each([false, true])('shows the saved summary at startup on %s compact trigger, updates on quotas/login signals without portal refresh, and refreshes only on open', async compact => {
  const f = mountUsagePanel({ compact }), u = user();
  const opener = menuTrigger();
  await waitFor(() => expect(quotaCalls(f, '/api/quotas')).toHaveLength(1));
  expect(quotaCalls(f, '/quota/refresh')).toHaveLength(0);
  await waitFor(() => expect(triggerLabel(opener)).toBe('엔진 실행 중 · Codex 123%'));
  if (!compact) expect(opener.textContent).toContain('Codex 123%');
  expect(opener.textContent).not.toContain('example.invalid');

  // Saved quotas update on quotas and login signals without opening the menu or calling /quota/refresh.
  f.state.quotas = [{ ...f.state.quotas[0], windows: [{ label: '5h', used_percent: 45, resets_at: '2099-01-01T00:00:00Z' }] }, ...f.state.quotas.slice(1)];
  await act(async () => f.store.tables({ project: 'A', tables: ['quotas'] }));
  await waitFor(() => expect(quotaCalls(f, '/api/quotas')).toHaveLength(2));
  await waitFor(() => expect(triggerLabel(opener)).toBe('엔진 실행 중 · Codex 45%'));
  f.state.quotas = [{ ...f.state.quotas[0], windows: [{ label: '5h', used_percent: 123.4, resets_at: '2099-01-01T00:00:00Z' }] }, ...f.state.quotas.slice(1)];
  await act(async () => f.store.tables({ project: 'A', tables: ['login'] }));
  await waitFor(() => expect(quotaCalls(f, '/api/quotas')).toHaveLength(3));
  expect(quotaCalls(f, '/quota/refresh')).toHaveLength(0);

  // Opening the menu sends /quota/refresh once without adding another /api/quotas GET.
  const readsBeforeOpen = quotaCalls(f, '/api/quotas').length;
  const usage = await openMenu(u, opener);
  await waitFor(() => expect(quotaCalls(f, '/quota/refresh')).toHaveLength(1));
  expect(quotaCalls(f, '/api/quotas')).toHaveLength(readsBeforeOpen);
  expect(within(usage).getByRole('menuitem', { name: /^Codex · 5h/ }).textContent).toContain('123%');
  expect(usage.textContent).not.toContain('example.invalid');
  expect(usage.textContent).not.toContain('Claude');
  await u.keyboard('{Escape}');
  await waitFor(() => expect(isOpen(opener)).toBe(false));
  expect(document.activeElement).toBe(opener);

  // Closed menu still updates the saved summary on a quotas signal without duplicating an unsettled refresh on reopen.
  const count = quotaCalls(f, '/api/quotas').length;
  await act(async () => f.store.tables({ project: 'A', tables: ['quotas'] }));
  await waitFor(() => expect(quotaCalls(f, '/api/quotas')).toHaveLength(count + 1));
  await openMenu(u, opener);
  expect(quotaCalls(f, '/quota/refresh')).toHaveLength(1);
});

it('preserves draft input and restores trigger focus on Escape when opened from the sidebar footer', async () => {
  const f = mountUsagePanel(), u = user();
  const input = screen.getByRole('textbox', { name: 'Message' }) as HTMLInputElement;
  await u.type(input, 'unsent message');
  const opener = menuTrigger();
  await openMenu(u, opener);
  await u.keyboard('{Escape}');
  await waitFor(() => expect(document.activeElement).toBe(opener));
  expect(input.value).toBe('unsent message');
  expect(location.pathname).toBe('/tasks');
  expect(quotaCalls(f, '/quota/refresh')).toHaveLength(1);
});

it('stops reads while hidden, settles a refresh, and lets a failed refresh retry from its row', async () => {
  const f = mountUsagePanel(), u = user();
  f.state.postStatus = 500;
  const usage = await openMenu(u);
  const retry = await within(usage).findByRole('menuitem', { name: /^조회 실패 · 다시 시도/ });
  expect(within(retry).getByRole('alert').textContent).toContain('portal unavailable');
  f.state.postStatus = 200;
  press(retry);
  await waitFor(() => expect(quotaCalls(f, '/quota/refresh')).toHaveLength(2));
  expect(isOpen()).toBe(true);
  expect(within(usageGroup()).getByRole('menuitem', { name: '조회 중…' })).toBeTruthy();
  f.state.quotas[0] = { ...f.state.quotas[0], observed_at: new Date(Date.now() + 1000).toISOString() };
  await act(async () => f.store.tables({ project: 'A', tables: ['quotas'] }));
  await waitFor(() => expect(within(usageGroup()).queryByRole('menuitem', { name: '조회 중…' })).toBeNull());
  await act(async () => f.store.setVisible(false));
  const count = quotaCalls(f, '/api/quotas').length;
  await act(async () => f.store.tables({ project: 'B', tables: ['quotas'] })); expect(quotaCalls(f, '/api/quotas')).toHaveLength(count);
  await act(async () => f.store.setVisible(true)); expect(quotaCalls(f, '/api/quotas')).toHaveLength(count + 1);
  await u.keyboard('{Escape}');
  await waitFor(() => expect(isOpen()).toBe(false));
  await openMenu(u);
  await waitFor(() => expect(quotaCalls(f, '/quota/refresh').length).toBeGreaterThanOrEqual(3));
});

it('times out a pending portal request and leaves no closed-menu reset work', async () => {
  vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout', 'setInterval', 'clearInterval'] });
  const f = mountUsagePanel();
  f.state.quotas[0] = { ...f.state.quotas[0], windows: [{ label: '5h', used_percent: 20, resets_at: new Date(Date.now() + 40000).toISOString() }] };
  await act(async () => fireEvent.click(menuTrigger()));
  expect(within(usageGroup()).getByRole('menuitem', { name: '조회 중…' })).toBeTruthy();
  await act(async () => vi.advanceTimersByTimeAsync(30001));
  expect(within(usageGroup()).getByRole('alert').textContent).toContain('조회 시간 초과');
  await act(async () => { fireEvent.keyDown(menuOf(menuTrigger()), { key: 'Escape' }); });
  expect(isOpen()).toBe(false);
  const count = quotaCalls(f, '/quota/refresh').length;
  await act(async () => vi.advanceTimersByTimeAsync(60000));
  expect(quotaCalls(f, '/quota/refresh')).toHaveLength(count);
});

it('distinguishes a first loading/failing quota read from a confirmed empty account list', async () => {
  const held = deferred<Response>();
  const f = mountUsagePanel({ quotaReply: held.promise, quotas: [] }), u = user();
  const opener = menuTrigger();
  expect(triggerLabel(opener)).toBe('엔진 실행 중 · 조회 중');
  await act(async () => held.resolve(Response.json({ error: 'first quota read failed' }, { status: 500 })));
  expect(triggerLabel(opener)).toBe('엔진 실행 중 · 조회 실패');
  const usage = await openMenu(u, opener);
  expect(within(usage).getByRole('alert').textContent).toContain('first quota read failed');
  expect(within(usage).queryByRole('menuitem', { name: '연결된 계정 없음' })).toBeNull();
  f.state.quotaReply = null;
  press(within(usage).getByRole('menuitem', { name: /^조회 실패 · 다시 시도/ }));
  const empty = await within(usageGroup()).findByRole('menuitem', { name: '연결된 계정 없음' });
  expect(empty.getAttribute('href')).toBe('/settings/accounts');
  await u.keyboard('{Escape}');
  await waitFor(() => expect(triggerLabel(opener)).toBe('엔진 실행 중'));
});

it.each(['transport', 'provider', 'refresh'])('keeps the observed value after a %s failure and marks the failure in the row and closed summary', async failure => {
  const f = mountUsagePanel({ quotas: [quotaRows()[0]] }), u = user();
  const opener = menuTrigger();
  await openMenu(u, opener);
  await within(usageGroup()).findByRole('menuitem', { name: /^Codex · 5h/ });
  if (failure === 'transport') f.state.quotaStatus = 500;
  else if (failure === 'provider') f.state.quotas[0] = { ...f.state.quotas[0], error: 'provider failed' };
  else {
    vi.useFakeTimers({ toFake: ['Date'] });
    vi.setSystemTime(Date.now() + 2000);
    f.state.quotas[0] = { ...f.state.quotas[0], observed_at: new Date(Date.now()).toISOString() };
    await act(async () => f.store.tables({ project: 'A', tables: ['quotas'] }));
    await waitFor(() => expect(within(usageGroup()).queryByRole('menuitem', { name: '조회 중…' })).toBeNull());
    vi.setSystemTime(Date.now() + 2000);
    await u.keyboard('{Escape}'); f.state.postStatus = 500;
    await openMenu(u, opener);
  }
  await act(async () => f.store.tables({ project: 'A', tables: ['quotas'] }));
  const reason = { transport: 'quota read failed', provider: 'provider failed', refresh: 'portal unavailable' }[failure]!;
  await waitFor(() => expect(usageGroup().textContent).toContain(reason));
  expect(within(usageGroup()).getByRole('menuitem', { name: /^Codex · 5h/ }).textContent).toContain('123%');
  await u.keyboard('{Escape}');
  await waitFor(() => expect(isOpen(opener)).toBe(false));
  expect(triggerLabel(opener)).toMatch(/^엔진 실행 중 · Codex 123% · 조회 실패/);
});

it('shows the disconnected and stopped-engine rows and suppresses external refresh with a stopped engine', async () => {
  const f = mountUsagePanel({ quotas: [], engine: 'stopped' });
  const usage = await openMenu(user());
  expect(await within(usage).findByRole('menuitem', { name: '연결된 계정 없음' })).toBeTruthy();
  expect(within(usage).getByRole('menuitem', { name: '엔진 정지' }).getAttribute('aria-disabled')).toBe('true');
  expect(quotaCalls(f, '/quota/refresh')).toHaveLength(0);
});

it('keeps a newer pending refresh intact when an earlier /quota/refresh POST fails late', async () => {
  vi.useFakeTimers({ toFake: ['Date'] });
  vi.setSystemTime(Date.parse('2026-06-01T00:00:00Z'));
  const f = mountUsagePanel(), u = user();
  const firstPost = deferred<Response>(), secondPost = deferred<Response>();
  f.state.postReply = firstPost.promise;
  await openMenu(u);
  await waitFor(() => expect(quotaCalls(f, '/quota/refresh')).toHaveLength(1));
  expect(within(usageGroup()).getByRole('menuitem', { name: '조회 중…' })).toBeTruthy();

  // Settle the first refresh within the same millisecond (no tracked accounts), restore accounts, close, and reopen.
  const original = f.state.quotas;
  f.state.quotas = [];
  await act(async () => f.store.tables({ project: 'A', tables: ['quotas'] }));
  await waitFor(() => expect(within(usageGroup()).queryByRole('menuitem', { name: '조회 중…' })).toBeNull());
  f.state.quotas = original;
  await act(async () => f.store.tables({ project: 'A', tables: ['quotas'] }));
  await u.keyboard('{Escape}');
  await waitFor(() => expect(isOpen()).toBe(false));

  f.state.postReply = secondPost.promise;
  await openMenu(u);
  await waitFor(() => expect(quotaCalls(f, '/quota/refresh')).toHaveLength(2));
  expect(within(usageGroup()).getByRole('menuitem', { name: '조회 중…' })).toBeTruthy();

  // Late failure of the first POST must not clear the same-millisecond newer pending refresh or show stale error.
  await act(async () => firstPost.resolve(Response.json({ error: 'stale failure' }, { status: 500 })));
  expect(within(usageGroup()).getByRole('menuitem', { name: '조회 중…' })).toBeTruthy();
  expect(within(usageGroup()).queryByRole('alert')).toBeNull();

  await act(async () => secondPost.resolve(Response.json({})));
});

it('shows an API key balance in its provider row, distinguishes unobserved from $0.00, and settles tracked:false keys immediately', async () => {
  vi.useFakeTimers({ toFake: ['Date'] });
  let clock = Date.parse('2026-06-01T00:00:00Z');
  const tick = (ms = 1000) => { clock += ms; vi.setSystemTime(clock); return new Date(clock).toISOString(); };
  vi.setSystemTime(clock);
  const f = mountUsagePanel({
    quotas: [{ provider: 'coral', key: 'coral', name: 'API 키 …1234', rank: 1, connected: true, kind: 'api_key', state: 'active', observed_at: '' }],
  }), u = user();
  const opener = menuTrigger();
  await waitFor(() => expect(quotaCalls(f, '/api/quotas')).toHaveLength(1));
  expect(quotaCalls(f, '/quota/refresh')).toHaveLength(0);

  // Coral-only refresh stays pending without observation and deduplicates reopen.
  let usage = await openMenu(u, opener);
  await waitFor(() => expect(quotaCalls(f, '/quota/refresh')).toHaveLength(1));
  expect(within(usage).getByRole('menuitem', { name: /^Coral/ }).textContent).toBe('Coral한도 정보 없음');
  expect(within(usage).getByRole('menuitem', { name: '조회 중…' })).toBeTruthy();
  await u.keyboard('{Escape}');
  usage = await openMenu(u, opener);
  expect(quotaCalls(f, '/quota/refresh')).toHaveLength(1);

  // Observation settles the wait and an observed $0.00 is a balance, not missing data.
  await u.keyboard('{Escape}');
  f.state.quotas = [{ ...f.state.quotas[0], credits: '$0.00', observed_at: tick() }];
  await act(async () => f.store.tables({ project: 'A', tables: ['quotas'] }));
  tick();
  usage = await openMenu(u, opener);
  await waitFor(() => expect(quotaCalls(f, '/quota/refresh')).toHaveLength(2));
  expect(within(usage).getByRole('menuitem', { name: /^Coral/ }).textContent).toBe('Coral · 잔액$0.00');

  // tracked:false key-only accounts complete immediately without an observation error.
  for (const provider of ['claude', 'hive'] as const) {
    tick();
    f.state.quotas = [{ provider, key: provider, name: 'API 키 …1234', rank: 1, connected: true, kind: 'api_key', state: 'active', tracked: false, credits: '', observed_at: '', error: 'quota unavailable' }];
    await act(async () => f.store.tables({ project: 'A', tables: ['quotas'] }));
    await u.keyboard('{Escape}');
    usage = await openMenu(u, opener);
    expect(within(usage).queryByRole('menuitem', { name: '조회 중…' })).toBeNull();
    expect(usage.textContent).not.toContain('quota unavailable');
  }
  expect(triggerLabel(opener)).toBe('엔진 실행 중');
});
