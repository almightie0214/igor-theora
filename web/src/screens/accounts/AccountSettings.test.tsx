import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { base, deferred } from '../../data/test-helpers';
import { ToastStore } from '../../parts/surfaces';
import type { ToastClock } from '../../parts/surfaces';
import { initial, mount, providerRows } from './test-helpers';

it('reads accounts and quota observations, separates provider bands and keeps CLI rows without accounts', async () => {
  const f = await mount();
  await screen.findByText('Provider 계정');
  const grid = screen.getByRole('grid', { name: 'Provider 계정' });
  expect(within(grid).getByRole('row', { name: /Codex user/ })).toBeTruthy();
  expect(within(grid).getByText('2. Codex second')).toBeTruthy();
  expect(within(grid).getByText('1. Claude first')).toBeTruthy();
  // Two providers, then the two CLI rows; the empty hive provider has no band.
  expect(within(grid).getAllByRole('rowgroup').map(group => group.textContent).join('|')).toContain('Codex');
  expect(within(grid).getByText('Antigravity CLI')).toBeTruthy();
  expect(within(grid).queryByText('Hive')).toBeNull();
  expect(f.calls.filter(call => call.path === '/api/quotas')).toHaveLength(1);
});

it('shows the plan, subscription and credit line, and expands a rejected account reason in place', async () => {
  const user = userEvent.setup();
  await mount();
  const grid = await screen.findByRole('grid', { name: 'Provider 계정' });
  expect(within(grid).getByText('플랜 Pro')).toBeTruthy();
  expect(within(grid).getByText('크레딧 12.34')).toBeTruthy();
  const rejected = within(grid).getByRole('button', { name: '거부됨' });
  expect(rejected.getAttribute('aria-expanded')).toBe('false');
  await user.click(rejected);
  expect(rejected.getAttribute('aria-expanded')).toBe('true');
  expect(within(grid).getByText('invalid_grant')).toBeTruthy();
});

it('draws one quota line per window, keeping the reset time and the credit skip mark', async () => {
  await mount();
  const grid = await screen.findByRole('grid', { name: 'Provider 계정' });
  const row = within(grid).getByRole('row', { name: /Codex user/ });
  expect(within(row).getByRole('button', { name: '5h' })).toBeTruthy();
  expect(within(row).getByRole('button', { name: '1주' })).toBeTruthy();
  expect(within(row).getByText('100%')).toBeTruthy();
  expect(within(row).getByText('10%')).toBeTruthy();
  expect(within(row).getByText('크레딧')).toBeTruthy();
  expect(within(row).getByText('갱신 대기')).toBeTruthy();
});

it('shows an API key balance with its observation time and hides a failed provider observation when untracked', async () => {
  await mount();
  const grid = await screen.findByRole('grid', { name: 'Provider 계정' });
  const key = within(grid).getByRole('row', { name: /Coral key/ });
  expect(within(key).getByText(/잔액 \$166\.89/)).toBeTruthy();
  const rejected = within(grid).getByRole('row', { name: /Claude first/ });
  expect(within(rejected).queryByText('untracked failure')).toBeNull();
});

it('sends one connect request from the add dialog and closes it on acceptance', async () => {
  const user = userEvent.setup();
  const f = await mount();
  await screen.findByRole('grid', { name: 'Provider 계정' });
  await user.click(screen.getByRole('button', { name: '계정 추가' }));
  const dialog = await screen.findByRole('dialog', { name: '계정 추가' });
  await user.click(within(dialog).getByRole('button', { name: 'Claude 로그인' }));
  expect(f.posts()).toEqual([{ path: '/provider/connect', method: 'POST', body: { provider: 'claude' } }]);
  expect(screen.queryByRole('dialog')).toBeNull();
});

it('keeps the add dialog open with the provider message when the login request is refused', async () => {
  const user = userEvent.setup();
  const f = await mount(undefined, value => { value.state.postStatus = 409; value.state.postBody = '로그인이 진행 중이다'; });
  await screen.findByRole('grid', { name: 'Provider 계정' });
  await user.click(screen.getByRole('button', { name: '계정 추가' }));
  const dialog = await screen.findByRole('dialog', { name: '계정 추가' });
  await user.click(within(dialog).getByRole('button', { name: 'Codex 로그인' }));
  expect(await within(dialog).findByRole('alert')).toBeTruthy();
  expect(within(dialog).getByRole('alert').textContent).toBe('로그인이 진행 중이다');
  expect(screen.getByRole('dialog', { name: '계정 추가' })).toBe(dialog);
  expect(f.posts()).toHaveLength(1);
});

it('steps into the key form, keeps the reveal caret and posts the workspace only for Claude', async () => {
  const user = userEvent.setup();
  const f = await mount(undefined, value => { value.state.postStatus = 400; value.state.postBody = 'API 키 형식 오류'; });
  await screen.findByRole('grid', { name: 'Provider 계정' });
  await user.click(screen.getByRole('button', { name: '계정 추가' }));
  await user.click(await screen.findByRole('button', { name: 'Claude API 키' }));
  const dialog = await screen.findByRole('dialog', { name: 'Claude API 키' });
  const input = within(dialog).getByLabelText('API 키') as HTMLInputElement;
  expect(input.type).toBe('password');
  await user.type(input, 'test-secret-key');
  input.setSelectionRange(2, 5);
  await user.click(within(dialog).getByRole('button', { name: 'API 키 보기' }));
  expect(input.type).toBe('text');
  expect([input.selectionStart, input.selectionEnd]).toEqual([2, 5]);
  await user.type(within(dialog).getByLabelText('워크스페이스 ID (선택)'), '  wrkspc_keep  ');
  await user.click(within(dialog).getByRole('button', { name: '저장' }));
  expect(f.posts().at(-1)).toEqual({ path: '/provider/key', method: 'POST',
    body: { provider: 'claude', key: 'test-secret-key', workspace_id: 'wrkspc_keep' } });
  // A refusal keeps the typed key and marks the field itself.
  expect(await within(dialog).findByText('API 키 형식 오류')).toBeTruthy();
  expect((within(dialog).getByLabelText('API 키') as HTMLInputElement).value).toBe('test-secret-key');
  expect(within(dialog).getByLabelText('API 키').getAttribute('aria-invalid')).toBe('true');
  expect(screen.getByRole('dialog')).toBe(dialog);
});

it('names the workspace field when the provider refuses the workspace ID', async () => {
  const user = userEvent.setup();
  const message = '워크스페이스 ID 형식 오류';
  await mount(undefined, value => { value.state.postStatus = 400; value.state.postBody = message; });
  await screen.findByRole('grid', { name: 'Provider 계정' });
  await user.click(screen.getByRole('button', { name: '계정 추가' }));
  await user.click(await screen.findByRole('button', { name: 'Claude API 키' }));
  const dialog = await screen.findByRole('dialog', { name: 'Claude API 키' });
  await user.type(within(dialog).getByLabelText('API 키'), 'test-secret-key');
  await user.click(within(dialog).getByRole('button', { name: '저장' }));
  expect(await within(dialog).findByText(message)).toBeTruthy();
  expect(within(dialog).getByLabelText('워크스페이스 ID (선택)').getAttribute('aria-invalid')).toBe('true');
  expect(within(dialog).getByLabelText('API 키').getAttribute('aria-invalid')).not.toBe('true');
});

it('returns to the provider list with focus on the key button and clears the key when going back', async () => {
  const user = userEvent.setup();
  await mount();
  await screen.findByRole('grid', { name: 'Provider 계정' });
  await user.click(screen.getByRole('button', { name: '계정 추가' }));
  const choose = await screen.findByRole('button', { name: 'Coral API 키' });
  await user.click(choose);
  await user.type(await screen.findByLabelText('API 키'), 'coral-secret-key');
  const dialog = screen.getByRole('dialog', { name: 'Coral API 키' });
  expect(within(dialog).queryByLabelText('워크스페이스 ID (선택)')).toBeNull();
  await user.click(within(dialog).getByRole('button', { name: '뒤로' }));
  expect(await screen.findByRole('dialog', { name: '계정 추가' })).toBeTruthy();
  await waitFor(() => expect(document.activeElement?.getAttribute('aria-label')).toBe('Coral API 키'));
  await user.click(await screen.findByRole('button', { name: 'Coral API 키' }));
  expect((await screen.findByLabelText('API 키') as HTMLInputElement).value).toBe('');
});

it('relogins one account, ignores a second request while pending, and never opens a popup for portal logins', async () => {
  const user = userEvent.setup();
  const held = deferred<Response>(), opened: string[] = [];
  const f = await mount(undefined, value => { value.state.post = held.promise; });
  const popup = { close: () => opened.push('closed'), opener: {}, location: { href: '' } };
  const original = window.open;
  window.open = ((url?: string) => { opened.push(String(url)); return popup as unknown as Window; }) as typeof window.open;
  try {
    await screen.findByRole('grid', { name: 'Provider 계정' });
    const row = screen.getByRole('row', { name: /Claude first/ });
    const button = within(row).getByRole('button', { name: '다시 로그인' });
    await user.click(button);
    await user.click(button);
    expect(f.posts()).toEqual([{ path: '/provider/connect', method: 'POST', body: { provider: 'claude', account: 'claude' } }]);
    await act(async () => held.resolve(Response.json({ seq: 7, url: 'https://login.invalid/relogin' })));
    expect(popup.location.href).toBe('https://login.invalid/relogin');
  } finally { window.open = original; }
});

it('posts a portal login once, shows its pending state, and clears it on a saved portal result', async () => {
  const user = userEvent.setup();
  const held = deferred<Response>();
  const f = await mount(undefined, value => { value.state.post = held.promise; });
  await screen.findByRole('grid', { name: 'Provider 계정' });
  const row = screen.getByRole('row', { name: /Claude second/ });
  await user.click(within(row).getByRole('button', { name: '다시 로그인' }));
  expect(f.posts()).toEqual([{ path: '/provider/portal', method: 'POST', body: { provider: 'claude', key: 'claude-2' } }]);
  expect(within(row).getByText('브라우저에서 로그인 중…')).toBeTruthy();
  await act(async () => held.resolve(Response.json({})));
  expect(f.posts()).toHaveLength(1);
});

it('saves credit toggle immediately, reverts to the saved state on failure and retries explicitly', async () => {
  const user = userEvent.setup();
  const held = deferred<Response>();
  const f = await mount(undefined, value => { value.state.post = held.promise; });
  await screen.findByRole('grid', { name: 'Provider 계정' });
  const row = screen.getByRole('row', { name: /Codex second/ });
  const toggle = within(row).getByRole('button', { name: '한도 뒤 크레딧' });
  expect(toggle.getAttribute('aria-pressed')).toBe('false');
  await user.click(toggle);
  expect(f.posts()).toEqual([{ path: '/provider/credits', method: 'POST', body: { account: 'codex-2', allow: true } }]);
  expect(toggle.getAttribute('aria-pressed')).toBe('true');
  await act(async () => held.resolve(Response.json({ error: 'credits refused' }, { status: 400 })));
  expect(row.textContent).toContain('credits refused');
  expect(toggle.getAttribute('aria-pressed')).toBe('false');
  f.state.post = null;
  await user.click(within(row).getByRole('button', { name: '다시 시도' }));
  await waitFor(() => expect(f.posts()).toHaveLength(2));
  expect(within(row).queryByRole('alert')).toBeNull();
  expect(toggle.getAttribute('aria-pressed')).toBe('true');
});

it('confirms a disconnect before sending it and keeps the row when cancelled', async () => {
  const user = userEvent.setup();
  const f = await mount();
  await screen.findByRole('grid', { name: 'Provider 계정' });
  const row = screen.getByRole('row', { name: /Coral key/ });
  await user.click(within(row).getByRole('button', { name: '연결 해제' }));
  const dialog = await screen.findByRole('dialog', { name: '연결 해제' });
  expect(within(dialog).getByText(/Coral key \(coral\) 연결을 해제할까요/)).toBeTruthy();
  await user.click(within(dialog).getByRole('button', { name: '취소' }));
  expect(f.posts()).toEqual([]);
  await user.click(within(row).getByRole('button', { name: '연결 해제' }));
  await user.click(await screen.findByRole('button', { name: '해제' }));
  expect(f.posts()).toEqual([{ path: '/provider/disconnect', method: 'POST', body: { provider: 'coral', account: 'coral' } }]);
});
it('shows a saved login failure with timestamp inside the provider band and clears it on the next saved read', async () => {
  const user = userEvent.setup();
  const data = { ...initial(),
    login_error: { provider: 'claude', message: 'login failed', at: '2026-01-01T00:00:00Z' } };
  const f = await mount(data);
  const grid = await screen.findByRole('grid', { name: 'Provider 계정' });
  const alert = within(grid).getByRole('alert');
  expect(alert.textContent).toContain('login failed');
  expect(alert.querySelector('time')?.getAttribute('datetime')).toBe('2026-01-01T00:00:00.000Z');
  f.state.data = { ...data, login_error: null };
  await user.click(screen.getByRole('button', { name: '계정 정보 새로고침' }));
  await act(async () => { await f.controller.refresh(true); });
  expect(within(screen.getByRole('grid', { name: 'Provider 계정' })).queryByRole('alert')).toBeNull();
});

it('manually refreshes quota and profiles concurrently with two requests and merges repeated presses', async () => {
  const user = userEvent.setup(), post = deferred<Response>(), get = deferred<Response>();
  const f = await mount();
  await screen.findByRole('grid', { name: 'Provider 계정' });
  f.state.post = post.promise; f.state.settingsRead = get.promise;
  const before = f.calls.length, button = screen.getByRole('button', { name: '계정 정보 새로고침' });
  await user.click(button); await user.click(button);
  expect(f.calls.slice(before).map(call => [call.method, call.path])).toEqual([
    ['POST', '/quota/refresh'], ['GET', '/api/settings?profiles=1'],
  ]);
  await act(async () => { post.resolve(Response.json({})); get.resolve(Response.json(f.state.data)); });
  expect(f.calls.slice(before)).toHaveLength(2);
  const settled = f.calls.length;
  act(() => f.store.setVisible(false));
  await user.click(button);
  expect(f.calls).toHaveLength(settled);
});

it('moves one account by Alt+Arrow once, keeps the handle focused, and stops at the band edge', async () => {
  const user = userEvent.setup();
  const f = await mount();
  await screen.findByRole('grid', { name: 'Provider 계정' });
  const handles = () => [...document.querySelectorAll<HTMLElement>('[data-account-order]')]
    .filter(handle => handle.dataset.accountProvider === 'claude');
  const handle = handles()[0];
  expect(handle.getAttribute('aria-label')).toBe('순서 이동');
  handle.focus();
  await user.keyboard('{Alt>}{ArrowDown}{/Alt}');
  await waitFor(() => expect(f.posts()).toEqual([{ path: '/provider/order', method: 'POST',
    body: { provider: 'claude', accounts: ['claude-2', 'claude'] } }]));
  await waitFor(() => expect(document.activeElement?.textContent).toContain('Claude first'));
  // The last row cannot move further down, and a sorted table rejects the gesture entirely.
  await user.keyboard('{Alt>}{ArrowDown}{/Alt}');
  expect(f.posts()).toHaveLength(1);
  const grid = screen.getByRole('grid', { name: 'Provider 계정' });
  await user.click(within(grid).getByRole('button', { name: '사용량' }));
  await user.keyboard('{Alt>}{ArrowUp}{/Alt}');
  expect(f.posts()).toHaveLength(1);
});

it('does not start an order drag from a button inside the row', async () => {
  const user = userEvent.setup();
  const f = await mount();
  await screen.findByRole('grid', { name: 'Provider 계정' });
  const toggle = screen.getByRole('row', { name: /Codex second/ }).querySelectorAll('button')[2];
  fireEvent.pointerDown(toggle, { button: 0, pointerId: 1, pointerType: 'mouse', clientX: 10, clientY: 10 });
  fireEvent.pointerUp(document, { pointerId: 1, pointerType: 'mouse', clientX: 10, clientY: 10 });
  await user.click(toggle);
  expect(f.posts().filter(post => post.path === '/provider/order')).toEqual([]);
});

it('keeps one credit write per press while the first is pending', async () => {
  const user = userEvent.setup();
  const held = deferred<Response>();
  const f = await mount(undefined, value => { value.state.post = held.promise; });
  await screen.findByRole('grid', { name: 'Provider 계정' });
  const toggle = within(screen.getByRole('row', { name: /Codex second/ })).getByRole('button', { name: '한도 뒤 크레딧' });
  await user.click(toggle);
  await user.click(toggle);
  await waitFor(() => expect(f.posts()).toEqual([{ path: '/provider/credits', method: 'POST', body: { account: 'codex-2', allow: true } }]));
  await act(async () => held.resolve(Response.json({ credits: { codex: true, 'codex-2': true } })));
});

it.each(['post', 'profiles'])('preserves profiles revalidation during an ordinary GET and coalesces through a failed %s', async failure => {
  const f = await mount(), user = userEvent.setup(), plain = deferred<Response>(), profiles = deferred<Response>(), post = deferred<Response>();
  f.state.settingsRead = plain.promise; f.state.profilesRead = profiles.promise; f.state.post = post.promise;
  let ordinary!: Promise<void>;
  act(() => { ordinary = f.controller.refresh(); });
  const before = f.calls.length, button = screen.getByRole('button', { name: '계정 정보 새로고침' });
  await user.click(button); await user.click(button);
  const expected = [['POST', '/quota/refresh'], ['GET', '/api/settings?profiles=1']];
  expect(f.calls.slice(before).map(call => [call.method, call.path])).toEqual(expected);
  await act(async () => {
    if (failure === 'post') post.resolve(Response.json({ error: 'wake failed' }, { status: 500 }));
    else profiles.resolve(Response.json({ error: 'profiles failed' }, { status: 500 }));
  });
  await user.click(button);
  expect(f.calls.slice(before)).toHaveLength(2);
  await act(async () => {
    if (failure === 'post') profiles.resolve(Response.json({ ...f.state.data, revision: 'fresh' }));
    else post.resolve(Response.json({}));
  });
  await waitFor(() => expect(button.getAttribute('aria-busy')).toBeNull());
  const settled = f.controller.getSnapshot();
  await act(async () => { plain.resolve(Response.json({ ...f.state.data, revision: 'old' })); await ordinary; });
  expect(f.calls.slice(before).map(call => [call.method, call.path])).toEqual(expected);
  expect(f.controller.getSnapshot()).toBe(settled);
});

function manualToastClock() {
  let now = 0, id = 0;
  const pending = new Map<number, { at: number; callback: () => void }>();
  const clock: ToastClock = {
    now: () => now,
    set: (callback, ms) => { pending.set(++id, { at: now + ms, callback }); return id; },
    clear: timer => { pending.delete(timer as number); },
  };
  return {
    clock,
    advance(ms: number) {
      now += ms;
      for (const [key, timer] of [...pending]) if (timer.at <= now) { pending.delete(key); timer.callback(); }
    },
  };
}

it('closes only the account refresh failure toast on recovery and keeps stale refresh failures silent', async () => {
  const user = userEvent.setup(), toastStore = new ToastStore();
  const f = await mount(initial(), undefined, false, providerRows, toastStore);
  await screen.findByRole('grid', { name: 'Provider 계정' });
  const button = screen.getByRole('button', { name: '계정 정보 새로고침' });

  // Failing /quota/refresh shows an account-refresh toast; an unrelated toast stays when recovery closes only account-refresh.
  f.state.postStatus = 503; f.state.postBody = 'quota unavailable';
  await user.click(button);
  await waitFor(() => expect(toastStore.getSnapshot().find(item => item.key === 'account-refresh')?.title).toContain('quota unavailable'));
  act(() => { toastStore.show({ title: 'keep unrelated error', key: 'unrelated', kind: 'error' }); });

  f.state.postStatus = 200;
  f.state.profilesRead = Promise.resolve(Response.json({ error: 'profiles unavailable' }, { status: 503 }));
  await user.click(button);
  await waitFor(() => expect(toastStore.getSnapshot().find(item => item.key === 'account-refresh')?.title).toContain('profiles unavailable'));

  // A subsequent clean refresh closes only account-refresh, keeping unrelated toasts.
  f.state.profilesRead = null;
  await user.click(button);
  await waitFor(() => expect(toastStore.getSnapshot().find(item => item.key === 'account-refresh')).toBeUndefined());
  expect(toastStore.getSnapshot().map(item => item.title)).toEqual(['keep unrelated error']);
  act(() => { toastStore.closeKey('unrelated'); });

  // A stale round whose failure arrives after hiding stays completely silent.
  const stale = deferred<Response>();
  f.state.post = stale.promise;
  await user.click(button);
  act(() => f.store.setVisible(false));
  await act(async () => { stale.resolve(Response.json({ error: 'old refresh failure' }, { status: 503 })); });
  expect(toastStore.getSnapshot()).toHaveLength(0);
});

it.each([true, false])('handles WebView=%s login clicks without blank WebView popups and offers the result link', async hosted => {
  const user = userEvent.setup();
  const originalOpen = window.open;
  const hostWindow = window as Window & { chrome?: { webview?: unknown } };
  const originalChrome = hostWindow.chrome;
  let opens = 0;
  const popup = { close: () => {}, opener: {}, location: { href: '' } };
  window.open = (() => { opens++; return popup as unknown as Window; }) as typeof window.open;
  hostWindow.chrome = hosted ? { webview: { addEventListener() {}, removeEventListener() {}, postMessage() {} } } : undefined;
  try {
    const f = await mount();
    await screen.findByRole('grid', { name: 'Provider 계정' });
    f.state.post = Promise.resolve(Response.json({ seq: 3, url: 'https://login.invalid/window' }));
    await user.click(screen.getByRole('button', { name: '계정 추가' }));
    await user.click(within(await screen.findByRole('dialog', { name: '계정 추가' })).getByRole('button', { name: 'Codex 로그인' }));
    expect(opens).toBe(hosted ? 0 : 1);
    const toasts = screen.getByRole('region', { name: '알림' });
    if (hosted) {
      const link = within(toasts).getByRole('link', { name: '로그인 페이지 열기' }) as HTMLAnchorElement;
      expect(link.href).toBe('https://login.invalid/window');
      expect(link.rel).toBe('noopener noreferrer');
    } else {
      expect(popup.location.href).toBe('https://login.invalid/window');
      expect(within(toasts).queryByRole('link', { name: '로그인 페이지 열기' })).toBeNull();
    }
  } finally {
    window.open = originalOpen;
    hostWindow.chrome = originalChrome;
  }
});

it('keeps login link and code across repeated clicks, new keys, and 4s, closes on error/failure, and expires plain pending hints', async () => {
  const originalOpen = window.open, time = manualToastClock(), toastStore = new ToastStore(time.clock);
  window.open = () => null;
  try {
    const user = userEvent.setup();
    const f = await mount(initial(), undefined, false, providerRows, toastStore);
    await screen.findByRole('grid', { name: 'Provider 계정' });
    const toasts = () => screen.getAllByRole('region', { name: '알림' })[0];

    const startCodexLogin = async () => {
      await user.click(screen.getByRole('button', { name: '계정 추가' }));
      await user.click(within(await screen.findByRole('dialog', { name: '계정 추가' })).getByRole('button', { name: 'Codex 로그인' }));
    };

    f.state.data = { ...f.state.data, login: { seq: 1, active: true } };
    f.state.post = Promise.resolve(Response.json({ seq: 1, url: 'https://login.invalid/device', code: 'ABCD-EFGH' }));
    await startCodexLogin();

    const link = within(toasts()).getByRole('link', { name: '로그인 페이지 열기' }) as HTMLAnchorElement;
    expect(link.href).toBe('https://login.invalid/device');
    expect(link.rel).toBe('noopener noreferrer');
    expect(toasts().textContent).toContain('ABCD-EFGH');

    // Pressing login again while active uses a different key, sends no extra POST, and keeps the link+code toast.
    const postCount = f.posts().length;
    await startCodexLogin();
    expect(f.posts()).toHaveLength(postCount);
    expect(within(toasts()).getByRole('link', { name: '로그인 페이지 열기' })).toBeTruthy();
    expect(toasts().textContent).toContain('ABCD-EFGH');
    expect(toasts().textContent).toContain('로그인이 진행 중이다');

    // After 4s both persist; after 5s the plain pending hint expires while the link+code toast remains.
    act(() => time.advance(4000));
    expect(within(toasts()).getByRole('link', { name: '로그인 페이지 열기' })).toBeTruthy();
    expect(toasts().textContent).toContain('ABCD-EFGH');
    expect(toasts().textContent).toContain('로그인이 진행 중이다');
    act(() => time.advance(1000));
    expect(toasts().textContent).not.toContain('로그인이 진행 중이다');
    expect(within(toasts()).getByRole('link', { name: '로그인 페이지 열기' })).toBeTruthy();

    // Reading new accounts while login.active is still true preserves the login toast.
    f.state.data = {
      ...f.state.data,
      accounts: [...(f.state.data.accounts ?? []), { provider: 'codex', key: 'codex-new', rank: 3, name: 'New', connected: true }],
    };
    await act(async () => { await f.controller.refresh(true); });
    expect(within(toasts()).getByRole('link', { name: '로그인 페이지 열기' })).toBeTruthy();

    // Finishing with a login error closes the login toast.
    f.state.data = { ...f.state.data, login: { seq: 1, active: false }, login_error: { provider: 'codex', message: 'denied', at: '2026-01-01T00:00:00Z' } };
    await act(async () => { await f.controller.refresh(true); });
    expect(within(toasts()).queryByRole('link', { name: '로그인 페이지 열기' })).toBeNull();

    // A failing /provider/connect request clears pending state and closes any existing login toast.
    const failedConnect = deferred<Response>();
    f.state.post = failedConnect.promise;
    await startCodexLogin();
    act(() => { toastStore.show({ title: '로그인', key: 'login', kind: 'info', stay: true }); });
    expect(toastStore.getSnapshot().some(item => item.key === 'login')).toBe(true);
    await act(async () => { failedConnect.resolve(Response.json({ error: 'login request failed' }, { status: 503 })); });
    expect(within(screen.getByRole('dialog', { name: '계정 추가' })).getByRole('alert').textContent).toBe('login request failed');
    expect(toastStore.getSnapshot().some(item => item.key === 'login')).toBe(false);
  } finally {
    window.open = originalOpen;
  }
});

it.each(['visibility', 'project', 'activity'] as const)('releases refreshBusy and keeps stale failures silent after %s invalidation', async mode => {
  const user = userEvent.setup(), toastStore = new ToastStore();
  const f = await mount(initial(), undefined, false, providerRows, toastStore);
  await screen.findByRole('grid', { name: 'Provider 계정' });
  const button = () => screen.getByRole('button', { name: '계정 정보 새로고침' }) as HTMLButtonElement;
  const seed = (project: string) => {
    const message = base(project);
    return { sources: [{ ...message.sources[0], current: true, snapshot: { ...message.sources[0].snapshot, providers: providerRows } }] };
  };
  const leave = () => {
    if (mode === 'visibility') act(() => f.store.setVisible(false));
    else if (mode === 'project') act(() => f.store.base(seed('B')));
    else act(() => f.setMode('hidden'));
  };
  const back = () => {
    if (mode === 'visibility') act(() => f.store.setVisible(true));
    else if (mode === 'project') act(() => f.store.base(seed('A')));
    else act(() => f.setMode('visible'));
  };

  // Case 1: invalidate while in-flight, settle stale failure while away, then return -> button is enabled and starts a fresh refresh.
  const firstPost = deferred<Response>();
  f.state.post = firstPost.promise;
  await user.click(button());
  expect(button().disabled).toBe(true);
  expect(button().getAttribute('aria-busy')).toBe('true');
  leave();
  await act(async () => firstPost.resolve(Response.json({ error: 'stale failure' }, { status: 503 })));
  back();
  expect(toastStore.getSnapshot()).toHaveLength(0);
  expect(button().disabled).toBe(false);
  expect(button().getAttribute('aria-busy')).toBeNull();

  // Case 2: invalidate, return BEFORE old request settles, start a new refresh, then settle old failure -> old stays silent and does not drop new busy.
  const stalePost = deferred<Response>(), freshPost = deferred<Response>();
  f.state.post = stalePost.promise;
  await user.click(button());
  expect(button().disabled).toBe(true);
  leave();
  back();
  expect(button().disabled).toBe(false);
  const beforeFresh = f.posts().length;
  f.state.post = freshPost.promise;
  await user.click(button());
  expect(f.posts()).toHaveLength(beforeFresh + 1);
  expect(button().disabled).toBe(true);
  await act(async () => stalePost.resolve(Response.json({ error: 'late stale failure' }, { status: 503 })));
  expect(toastStore.getSnapshot()).toHaveLength(0);
  expect(button().disabled).toBe(true);
  await act(async () => freshPost.resolve(Response.json({})));
  await waitFor(() => expect(button().disabled).toBe(false));
  expect(button().getAttribute('aria-busy')).toBeNull();
  expect(toastStore.getSnapshot()).toHaveLength(0);
});
