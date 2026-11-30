import { act, fireEvent, screen, within, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it, vi } from 'vitest';
import { deferred } from '../../data/test-helpers';
import { mountUsagePanel, quotaRows } from './test-helpers';
import './charts/testData';

const mountUsageQuotasFirst = () => quotaRows()[0];

const user = () => userEvent.setup();
const quotaCalls = (f: ReturnType<typeof mountUsagePanel>, path: string) => f.calls.filter(call => call.url.pathname === path);
const menuTrigger = () => within(screen.getByRole('navigation', { name: '탐색' }))
  .getByRole('button', { name: /^(?:엔진 실행 중|엔진 꺼짐)/ });
const triggerLabel = (button: HTMLElement) => button.getAttribute('aria-label') ?? button.textContent ?? '';
const findMenu = () => screen.findByRole('dialog', { name: '메뉴' });
const queryMenu = () => screen.queryByRole('dialog', { name: '메뉴' });

afterEach(() => { vi.useRealTimers(); localStorage.clear(); });

it.each([false, true])('shows the saved summary at startup on %s compact trigger, updates on quotas/login signals without portal refresh, and refreshes only on open', async compact => {
  const f = mountUsagePanel({ compact }), u = user();
  const opener = menuTrigger();
  await waitFor(() => expect(quotaCalls(f, '/api/quotas')).toHaveLength(1));
  expect(quotaCalls(f, '/quota/refresh')).toHaveLength(0);
  await waitFor(() => expect(triggerLabel(opener)).toMatch(/Codex · al\*\*\*@example\.invalid · 123% · 5h/));
  if (!compact) expect(opener.textContent).toContain('Codex · al***@example.invalid · 123% · 5h');

  // Saved quotas update on quotas and login signals without opening the panel or calling /quota/refresh.
  f.state.quotas = [{ ...f.state.quotas[0], windows: [{ label: '5h', used_percent: 45, resets_at: '2099-01-01T00:00:00Z' }] }, ...f.state.quotas.slice(1)];
  await act(async () => f.store.tables({ project: 'A', tables: ['quotas'] }));
  await waitFor(() => expect(quotaCalls(f, '/api/quotas')).toHaveLength(2));
  expect(quotaCalls(f, '/quota/refresh')).toHaveLength(0);
  await waitFor(() => expect(triggerLabel(opener)).toMatch(/45% · 5h/));
  f.state.quotas = [{ ...f.state.quotas[0], windows: [{ label: '5h', used_percent: 123.4, resets_at: '2099-01-01T00:00:00Z' }] }, ...f.state.quotas.slice(1)];
  await act(async () => f.store.tables({ project: 'A', tables: ['login'] }));
  await waitFor(() => expect(quotaCalls(f, '/api/quotas')).toHaveLength(3));
  expect(quotaCalls(f, '/quota/refresh')).toHaveLength(0);

  // Opening the menu sends /quota/refresh once without adding another /api/quotas GET.
  const readsBeforeOpen = quotaCalls(f, '/api/quotas').length;
  await u.click(opener);
  const panel = await findMenu();
  await waitFor(() => expect(quotaCalls(f, '/quota/refresh')).toHaveLength(1));
  expect(quotaCalls(f, '/api/quotas')).toHaveLength(readsBeforeOpen);
  expect(panel.textContent).toContain('al***@example.invalid'); expect(panel.textContent).not.toContain('alpha@example.invalid');
  expect(panel.textContent).not.toContain('Disconnected'); expect(panel.textContent).not.toContain('untracked error');
  expect(within(panel).getByRole('button', { name: '2. 계정 2' })).toBeTruthy(); expect(panel.textContent).toContain('123%');
  await u.click(within(panel).getByRole('button', { name: '거부됨' })); expect(panel.textContent).toContain('denied <safe>');
  expect(panel.querySelector('safe')).toBeNull();
  const account = within(panel).getByRole('button', { name: '2. 계정 2' }); account.focus(); await u.keyboard(' ');
  expect(account.getAttribute('aria-pressed')).toBe('true'); expect(localStorage.getItem('quota')).toBe('codex-2');
  await u.keyboard('{Escape}'); await waitFor(() => expect(queryMenu()).toBeNull());
  expect(document.activeElement).toBe(opener);
  expect(triggerLabel(opener)).toMatch(/Codex · 계정 2 · API 크레딧/);

  // Closed menu still updates saved summary on quotas signal without duplicating an unsettled refresh on reopen.
  const count = quotaCalls(f, '/api/quotas').length;
  await act(async () => f.store.tables({ project: 'A', tables: ['quotas'] }));
  await waitFor(() => expect(quotaCalls(f, '/api/quotas')).toHaveLength(count + 1));
  await u.click(opener); await findMenu();
  expect(quotaCalls(f, '/quota/refresh')).toHaveLength(1);
});

it('preserves draft input and restores trigger focus on Escape when opened from the sidebar footer', async () => {
  const f = mountUsagePanel(), u = user();
  const input = screen.getByRole('textbox', { name: 'Message' }) as HTMLInputElement;
  await u.type(input, 'unsent message');
  const opener = menuTrigger();
  await u.click(opener);
  const panel = await findMenu();
  await waitFor(() => expect(panel.contains(document.activeElement)).toBe(true));
  await u.keyboard('{Escape}');
  await waitFor(() => expect(document.activeElement).toBe(opener));
  expect(input.value).toBe('unsent message');
  expect(location.pathname).toBe('/tasks');
  expect(quotaCalls(f, '/quota/refresh')).toHaveLength(1);
});

it('stops reads and timers while hidden, settles observations, and allows a failed refresh to retry', async () => {
  const f = mountUsagePanel(), u = user();
  f.state.postStatus = 500;
  await u.click(menuTrigger());
  const panel = await findMenu();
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
  await u.keyboard('{Escape}'); await u.click(menuTrigger());
  await waitFor(() => expect(quotaCalls(f, '/quota/refresh').length).toBeGreaterThanOrEqual(3));
});

it('times out a pending portal request and leaves no closed-panel reset work', async () => {
  vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout', 'setInterval', 'clearInterval'] });
  const f = mountUsagePanel();
  f.state.quotas[0] = { ...f.state.quotas[0], windows: [{ label: '5h', used_percent: 20, resets_at: new Date(Date.now() + 40000).toISOString() }] };
  await act(async () => fireEvent.click(menuTrigger()));
  const panel = screen.getByRole('dialog', { name: '메뉴' });
  expect(within(panel).getByText('조회 중…')).toBeTruthy();
  await act(async () => vi.advanceTimersByTimeAsync(30001));
  expect(within(panel).getByRole('alert').textContent).toContain('조회 시간 초과');
  await act(async () => { fireEvent.keyDown(document, { key: 'Escape' }); });
  expect(queryMenu()).toBeNull();
  const count = quotaCalls(f, '/quota/refresh').length;
  await act(async () => vi.advanceTimersByTimeAsync(60000));
  expect(quotaCalls(f, '/quota/refresh')).toHaveLength(count);
});

it('distinguishes a first loading/failing quota read from a confirmed empty account list in the trigger summary', async () => {
  const held = deferred<Response>();
  const f = mountUsagePanel({ quotaReply: held.promise, quotas: [] }), u = user();
  const opener = menuTrigger();
  expect(opener.textContent).toContain('조회 중'); expect(opener.textContent).not.toContain('연결된 계정 없음');
  await act(async () => held.resolve(Response.json({ error: 'first quota read failed' }, { status: 500 })));
  expect(opener.textContent).toContain('미확인'); expect(opener.textContent).toContain('조회 실패'); expect(opener.textContent).toContain('관측 없음');
  expect(opener.textContent).not.toContain('연결된 계정 없음');
  await u.click(opener);
  const panel = await findMenu();
  expect(within(panel).getByRole('alert').textContent).toContain('first quota read failed');
  f.state.quotaReply = null;
  await u.click(within(panel).getByRole('button', { name: '다시 시도' }));
  await within(panel).findByRole('link', { name: '계정 연결 설정' });
  await u.keyboard('{Escape}'); expect(opener.textContent).toContain('연결된 계정 없음'); expect(opener.textContent).not.toContain('조회 실패');
});

it.each(['transport', 'provider', 'provider-unobserved', 'refresh'])('retains observed quota values and their timestamp after %s failure, including the closed trigger summary', async failure => {
  const f = mountUsagePanel({ quotas: [mountUsageQuotasFirst()] }), u = user();
  const opener = menuTrigger();
  await u.click(opener); let panel = await findMenu();
  await within(panel).findByText('123%');
  if (failure === 'transport') f.state.quotaStatus = 500;
  else if (failure.startsWith('provider')) f.state.quotas[0] = { ...f.state.quotas[0], error: 'provider failed', observed_at: failure === 'provider' ? f.state.quotas[0].observed_at : '' };
  else {
    vi.useFakeTimers({ toFake: ['Date'] });
    vi.setSystemTime(Date.now() + 2000);
    f.state.quotas[0] = { ...f.state.quotas[0], observed_at: new Date(Date.now()).toISOString() };
    await act(async () => f.store.tables({ project: 'A', tables: ['quotas'] }));
    await waitFor(() => expect(within(panel).queryByText('조회 중…')).toBeNull());
    vi.setSystemTime(Date.now() + 2000);
    await u.keyboard('{Escape}'); f.state.postStatus = 500; await u.click(opener);
    panel = await findMenu();
  }
  await act(async () => f.store.tables({ project: 'A', tables: ['quotas'] }));
  const observed = failure !== 'provider-unobserved';
  await waitFor(() => expect(panel.textContent).toContain(observed ? '마지막 확인' : '관측 없음'));
  expect(panel.textContent).toContain('123%');
  const observation = panel.querySelector<HTMLDetailsElement>('.usage-panel-account details')!;
  expect(observation.querySelector('time')?.dateTime).toBe(observed ? new Date(f.state.quotas[0].observed_at).toISOString() : undefined);
  await u.keyboard('{Escape}');
  expect(opener.textContent).toContain('123%'); expect(opener.textContent).toContain('조회 실패'); expect(opener.textContent).toContain(observed ? '마지막 확인' : '관측 없음');
  expect(triggerLabel(opener)).toMatch(/조회 실패/);
});

it('shows disconnected empty state and suppresses external refresh with a stopped engine', async () => {
  const f = mountUsagePanel({ quotas: [], engine: 'stopped' });
  await user().click(menuTrigger());
  const panel = await findMenu();
  expect(await within(panel).findByRole('link', { name: '계정 연결 설정' })).toBeTruthy();
  expect(within(panel).getByText('엔진 정지')).toBeTruthy(); expect(quotaCalls(f, '/quota/refresh')).toHaveLength(0);
});

it('keeps a newer pending refresh intact when an earlier /quota/refresh POST fails late', async () => {
  vi.useFakeTimers({ toFake: ['Date'] });
  const baseTime = Date.parse('2026-06-01T00:00:00Z');
  vi.setSystemTime(baseTime);
  const f = mountUsagePanel(), u = user();
  const firstPost = deferred<Response>(), secondPost = deferred<Response>();
  f.state.postReply = firstPost.promise;
  await u.click(menuTrigger());
  const panel = await findMenu();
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
  await waitFor(() => expect(queryMenu()).toBeNull());

  f.state.postReply = secondPost.promise;
  await u.click(menuTrigger());
  const reopened = await findMenu();
  await waitFor(() => expect(quotaCalls(f, '/quota/refresh')).toHaveLength(2));
  expect(within(reopened).getByText('조회 중…')).toBeTruthy();

  // Late failure of the first POST must not clear the same-millisecond newer pending refresh or show stale error.
  await act(async () => firstPost.resolve(Response.json({ error: 'stale failure' }, { status: 500 })));
  expect(within(reopened).getByText('조회 중…')).toBeTruthy();
  expect(within(reopened).queryByRole('alert')).toBeNull();

  await act(async () => secondPost.resolve(Response.json({})));
});

it('matches API key balances across summary and panel, distinguishes unobserved from $0.00, deduplicates Coral-only wait and settles tracked:false keys immediately', async () => {
  vi.useFakeTimers({ toFake: ['Date'] });
  let clock = Date.parse('2026-06-01T00:00:00Z');
  const tick = (ms = 1000) => { clock += ms; vi.setSystemTime(clock); return new Date(clock).toISOString(); };
  vi.setSystemTime(clock);
  localStorage.setItem('quota', 'coral');
  const f = mountUsagePanel({
    quotas: [{ provider: 'coral', key: 'coral', name: 'API 키 …1234', rank: 1, connected: true, kind: 'api_key', state: 'active', observed_at: '' }],
  }), u = user();
  const opener = menuTrigger();
  await waitFor(() => expect(opener.textContent).toContain('Coral · API 키 …1234 · API 크레딧'));
  expect(opener.textContent).not.toContain('—');
  expect(quotaCalls(f, '/quota/refresh')).toHaveLength(0);

  // Coral-only refresh stays pending without observation and deduplicates reopen.
  await u.click(opener);
  let panel = await findMenu();
  await waitFor(() => expect(quotaCalls(f, '/quota/refresh')).toHaveLength(1));
  expect(within(panel).getByText('API 크레딧')).toBeTruthy();
  expect(within(panel).getByText('조회 중…')).toBeTruthy();
  await act(async () => f.store.tables({ project: 'A', tables: ['quotas'] }));
  expect(within(panel).getByText('조회 중…')).toBeTruthy();
  await u.keyboard('{Escape}');
  await u.click(opener);
  panel = await findMenu();
  expect(quotaCalls(f, '/quota/refresh')).toHaveLength(1);
  expect(within(panel).getByText('조회 중…')).toBeTruthy();

  // Observation settles wait (including while closed) and distinguishes $0.00 from unobserved API 크레딧.
  await u.keyboard('{Escape}');
  const firstObserved = tick();
  f.state.quotas = [{ ...f.state.quotas[0], credits: '$0.00', observed_at: firstObserved }];
  await act(async () => f.store.tables({ project: 'A', tables: ['quotas'] }));
  await waitFor(() => expect(opener.textContent).toContain('잔액 $0.00'));
  expect(opener.textContent).not.toContain('API 크레딧');
  tick();
  await u.click(opener);
  panel = await findMenu();
  await waitFor(() => expect(quotaCalls(f, '/quota/refresh')).toHaveLength(2));
  expect(within(panel).getByText('조회 중…')).toBeTruthy();
  expect(within(panel).getByText('잔액 $0.00')).toBeTruthy();

  // Updated balance $34.14 appears in both panel and summary; later query error retains last good balance + timestamp.
  const goodObserved = tick();
  f.state.quotas = [{ ...f.state.quotas[0], credits: '$34.14', observed_at: goodObserved }];
  await act(async () => f.store.tables({ project: 'A', tables: ['quotas'] }));
  await waitFor(() => expect(within(panel).queryByText('조회 중…')).toBeNull());
  expect(within(panel).getByText('잔액 $34.14')).toBeTruthy();
  expect(opener.textContent).toContain('잔액 $34.14');
  tick();
  await u.keyboard('{Escape}');
  await u.click(opener);
  panel = await findMenu();
  await waitFor(() => expect(quotaCalls(f, '/quota/refresh')).toHaveLength(3));
  expect(within(panel).getByText('조회 중…')).toBeTruthy();
  f.state.quotas = [{ ...f.state.quotas[0], error: 'quota unavailable', error_at: tick() }];
  await act(async () => f.store.tables({ project: 'A', tables: ['quotas'] }));
  await waitFor(() => expect(within(panel).queryByText('조회 중…')).toBeNull());
  expect(panel.textContent).toContain('잔액 $34.14');
  expect(panel.textContent).toContain('quota unavailable');
  expect(panel.textContent).toContain('마지막 확인');
  expect(opener.textContent).toContain('잔액 $34.14');
  expect(opener.textContent).toContain('quota unavailable');
  expect(opener.textContent).toContain('마지막 확인');

  // tracked:false key-only accounts complete immediately without observation/error, while transport failures still surface.
  for (const provider of ['claude', 'hive'] as const) {
    tick();
    f.state.quotas = [{ provider, key: provider, name: 'API 키 …1234', rank: 1, connected: true, kind: 'api_key', state: 'active', tracked: false, credits: '', observed_at: '', error: 'quota unavailable' }];
    await act(async () => f.store.tables({ project: 'A', tables: ['quotas'] }));
    await u.keyboard('{Escape}');
    await u.click(opener);
    panel = await findMenu();
    expect(within(panel).queryByText('조회 중…')).toBeNull();
    expect(within(panel).getByText('API 크레딧')).toBeTruthy();
    expect(panel.textContent).not.toContain('quota unavailable');
    expect(panel.textContent).not.toContain('마지막 확인');
    expect(opener.textContent).toContain('API 크레딧');
    expect(opener.textContent).not.toContain('quota unavailable');
    expect(opener.textContent).not.toContain('마지막 확인');
  }
  f.state.quotaStatus = 500;
  await act(async () => f.store.tables({ project: 'A', tables: ['quotas'] }));
  await waitFor(() => expect(panel.textContent).toContain('quota read failed'));
  expect(opener.textContent).toContain('quota read failed');
});

it('shows 미확인 without a trailing percent or zero when judge PC total is unknown', async () => {
  const f = mountUsagePanel({
    judge: {
      name: 'Jev', url: 'https://typesafe.invalid', status: '정상', pc_month_cost: null, cap: '$5', percent: null,
      today: { requests: 1, input: 1, output: 1, cost: '$0.0100' }, month: { requests: 2, input: 2, output: 2, cost: '$0.0100' }, all: { requests: 3, input: 3, output: 3, cost: '$0.0100' },
    },
  });
  await user().click(menuTrigger());
  const panel = await findMenu();
  expect(panel.textContent).toContain('PC 전체 · 이번 달 (UTC) 미확인 (추정) / $5 · 미확인');
  expect(panel.textContent).not.toContain('미확인%');
  expect(panel.textContent).not.toContain('$0.0000');
  expect(panel.textContent).not.toContain('$0.0100');
  expect(f.calls.some(call => call.url.pathname === '/api/quotas')).toBe(true);
});
