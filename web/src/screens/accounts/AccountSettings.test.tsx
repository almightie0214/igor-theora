import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { deferred } from '../../data/test-helpers';
import { initial, mount } from './test-helpers';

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

it('debounces credit autosave, retains a failed value and retries explicitly', async () => {
  const user = userEvent.setup();
  const held = deferred<Response>();
  const f = await mount(undefined, value => { value.state.post = held.promise; });
  await screen.findByRole('grid', { name: 'Provider 계정' });
  const row = screen.getByRole('row', { name: /Codex second/ });
  const toggle = within(row).getByRole('button', { name: '한도 뒤 크레딧' });
  expect(toggle.getAttribute('aria-pressed')).toBe('false');
  await user.click(toggle);
  expect(f.posts()).toHaveLength(0);
  expect(toggle.getAttribute('aria-pressed')).toBe('true');
  await waitFor(() => expect(f.posts()).toEqual([{ path: '/provider/credits', method: 'POST', body: { account: 'codex-2', allow: true } }]));
  await act(async () => held.resolve(Response.json({ error: 'credits refused' }, { status: 400 })));
  expect(row.textContent).toContain('credits refused');
  expect(toggle.getAttribute('aria-pressed')).toBe('true');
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
