import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it, vi } from 'vitest';
import { useReload } from '../../header/ReloadBoundary';
import { mountAssistant } from './test-helpers';
import { base, deferred } from '../../data/test-helpers';

afterEach(() => { vi.useRealTimers(); });
function press(target: Element) {
  fireEvent.pointerDown(target);
  fireEvent.pointerUp(target);
  fireEvent.click(target);
}

it.each([['웹 페이지 읽기', { preset: 'fetch' }], ['웹 검색', { preset: 'search' }], ['GitHub', { preset: 'github', token: 'secret-pat' }]])('MCP preset %s uses one write, preserves an incomplete custom draft, and reports its next-turn effect', async (name, body) => {
  const f = mountAssistant('mcp', []), user = userEvent.setup();
  await screen.findByText('서버가 없습니다. 아래 프리셋이나 직접 추가를 쓰세요.');
  fireEvent.change(screen.getByLabelText('GitHub PAT'), { target: { value: 'secret-pat' } });
  await user.click(screen.getByText('직접 추가'));
  fireEvent.change(screen.getByRole('textbox', { name: '이름' }), { target: { value: 'custom-draft' } });
  fireEvent.change(screen.getByLabelText('토큰 (선택)'), { target: { value: 'custom-token' } });
  f.calls.length = 0;
  await user.click(screen.getByRole('button', { name: String(name) }));
  await screen.findByText(/다음 설계 턴부터 적용됩니다./);
  expect(f.calls).toEqual([{ path: '/mcp/add', method: 'POST', body }]);
  expect((screen.getByLabelText('GitHub PAT') as HTMLInputElement).value).toBe(name === 'GitHub' ? '' : 'secret-pat');
  expect((screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement).value).toBe('custom-draft');
  expect((screen.getByLabelText('토큰 (선택)') as HTMLInputElement).value).toBe('custom-token');
});

it('MCP custom add validates incomplete bundles without posting, autosaves when valid, reverts with retry on failure, locks writers, and confirms deletion', async () => {
  const f = mountAssistant('mcp'), user = userEvent.setup();
  await screen.findByText('연결됨'); await user.click(screen.getByText('직접 추가'));
  const custom = within(screen.getByText('직접 추가').closest('details')!);
  expect(custom.queryByRole('button', { name: '취소' })).toBeNull();
  expect(custom.queryByRole('button', { name: '추가' })).toBeNull();

  // Incomplete custom server shows reason and never posts.
  fireEvent.change(screen.getByLabelText('GitHub PAT'), { target: { value: 'keep-pat' } });
  fireEvent.change(custom.getByLabelText('이름'), { target: { value: 'notes' } });
  expect(custom.getByText('명령 또는 HTTPS URL 중 하나만 입력하세요.')).toBeTruthy();
  f.calls.length = 0;

  // Completing name + command (+ optional fields) writes once after 0.5s; failure keeps saved servers and offers retry.
  f.state.status = 400;
  fireEvent.change(custom.getByLabelText('명령 (공백으로 구분)'), { target: { value: 'notes server' } });
  fireEvent.change(custom.getByLabelText('토큰 (선택)'), { target: { value: 'keep-token' } });
  fireEvent.change(custom.getByLabelText('읽기 도구 (공백으로 구분)'), { target: { value: 'read list' } });
  await screen.findByText('save refused');
  expect(f.calls).toHaveLength(1);
  expect(screen.queryByText('notes')).toBeNull();
  expect((custom.getByRole('textbox', { name: '이름' }) as HTMLInputElement).value).toBe('');
  expect((screen.getByLabelText('GitHub PAT') as HTMLInputElement).value).toBe('keep-pat');

  // Retry locks all writers while pending and adds the server on success.
  f.state.status = 200; const held = deferred<Response>(); f.state.post = held.promise;
  await user.click(screen.getByRole('button', { name: '다시 시도' }));
  expect(screen.getByRole('button', { name: '웹 검색' }).hasAttribute('disabled')).toBe(true);
  await user.click(screen.getByRole('button', { name: '웹 검색' })); expect(f.calls).toHaveLength(2);
  await act(async () => held.resolve(Response.json({}))); f.state.post = null;
  await screen.findByText('notes');
  expect(f.calls[1].body).toEqual({ name: 'notes', command: 'notes server', url: '', token: 'keep-token', tools: 'read list' });
  expect((screen.getByLabelText('GitHub PAT') as HTMLInputElement).value).toBe('keep-pat');

  const table = within(screen.getByRole('grid', { name: 'MCP' }));
  const row = table.getAllByRole('row').find(row => row.textContent?.includes('notes'))!;
  await user.click(within(row).getByRole('button', { name: '삭제' }));
  let dialog = within(await screen.findByRole('dialog')); await user.keyboard('{Escape}');
  expect(f.calls).toHaveLength(2);
  await user.click(within(row).getByRole('button', { name: '삭제' })); dialog = within(await screen.findByRole('dialog'));
  await user.click(dialog.getByRole('button', { name: '삭제' }));
  await waitFor(() => expect(screen.queryByText('notes')).toBeNull());
  expect(f.calls[2]).toEqual({ path: '/mcp/delete', method: 'POST', body: { name: 'notes' } });
});

it('rejects invalid MCP names and non-HTTPS URLs with clear reasons without writing', async () => {
  const f = mountAssistant('mcp', []), user = userEvent.setup();
  await screen.findByText('서버가 없습니다. 아래 프리셋이나 직접 추가를 쓰세요.');
  await user.click(screen.getByText('직접 추가'));
  const custom = within(screen.getByText('직접 추가').closest('details')!);
  f.calls.length = 0;

  fireEvent.change(custom.getByLabelText('이름'), { target: { value: 'BAD_NAME' } });
  expect(custom.getByText('MCP 서버 이름은 영문 소문자·숫자·하이픈 1~16자입니다.')).toBeTruthy();
  fireEvent.change(custom.getByLabelText('이름'), { target: { value: 'docs' } });
  fireEvent.change(custom.getByLabelText('또는 HTTPS URL'), { target: { value: 'http://insecure.invalid' } });
  expect(custom.getByText('사용자 정보 없는 https:// 주소를 입력하세요.')).toBeTruthy();
  expect(f.calls).toHaveLength(0);

  fireEvent.change(custom.getByLabelText('또는 HTTPS URL'), { target: { value: 'https://docs.invalid/mcp' } });
  await screen.findByText('docs');
  expect(f.calls).toEqual([{ path: '/mcp/add', method: 'POST', body: { name: 'docs', command: '', url: 'https://docs.invalid/mcp', token: '', tools: '' } }]);
});

it('a read started before a successful MCP write cannot erase its acknowledged row', async () => {
  const f = mountAssistant('mcp', []), user = userEvent.setup();
  await screen.findByText('서버가 없습니다. 아래 프리셋이나 직접 추가를 쓰세요.');
  const old = deferred<Response>(); f.state.mcpRead = old.promise;
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  await user.click(screen.getByRole('button', { name: '웹 페이지 읽기' }));
  await screen.findByRole('button', { name: /fetch.*uvx/ });
  await act(async () => old.resolve(Response.json({ servers: [] })));
  expect(screen.getByRole('button', { name: /fetch.*uvx/ })).toBeTruthy();
});

it('MCP read failure is explicit and does not erase a custom form during visibility resync', async () => {
  const f = mountAssistant('mcp'), user = userEvent.setup(); await screen.findByText('연결됨');
  await user.click(screen.getByText('직접 추가')); fireEvent.change(screen.getByRole('textbox', { name: '이름' }), { target: { value: 'unsaved' } });
  f.state.mcpStatus = 500;
  act(() => { f.store.setVisible(false); f.store.tables({ project: 'A', tables: ['login'] }); });
  act(() => f.store.setVisible(true));
  await screen.findByRole('alert');
  expect((screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement).value).toBe('unsaved');
  expect(screen.getByText('연결됨')).toBeTruthy();
});

it('keeps the read-failure notice and never claims an unconfirmed empty list while the retry round runs', async () => {
  const f = mountAssistant('mcp', []);
  await screen.findByText('서버가 없습니다. 아래 프리셋이나 직접 추가를 쓰세요.');
  f.state.mcpStatus = 500;
  f.state.mcpRead = null;
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  await screen.findByRole('alert');
  expect(screen.getByText('조회 실패')).toBeTruthy();
  const retry = deferred<Response>();
  f.state.mcpStatus = 200;
  f.state.mcpRead = retry.promise;
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  expect(f.mcpSignals).toHaveLength(3);
  expect(screen.getByRole('alert')).toBeTruthy();
  expect(screen.getByText('조회 실패')).toBeTruthy();
  expect(screen.queryByText('서버가 없습니다. 아래 프리셋이나 직접 추가를 쓰세요.')).toBeNull();
  await act(async () => retry.resolve(Response.json({ servers: [{ name: 'recovered', kind: 'url', url: 'https://ok.invalid', state: 'connected', tool_count: 1 }] })));
  await screen.findByText('recovered');
  expect(screen.queryByRole('alert')).toBeNull();
});

it('does not abort an in-flight MCP read on login signals and runs one follow-up round', async () => {
  const f = mountAssistant('mcp', []);
  await screen.findByText('서버가 없습니다. 아래 프리셋이나 직접 추가를 쓰세요.');
  const first = deferred<Response>(), second = deferred<Response>();
  f.state.mcpRead = first.promise;
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  expect(f.mcpSignals).toHaveLength(2);
  act(() => {
    f.store.tables({ project: 'A', tables: ['login'] });
    f.store.tables({ project: 'A', tables: ['login'] });
  });
  expect(f.mcpSignals).toHaveLength(2);
  expect(f.mcpSignals[1]?.aborted).toBe(false);
  f.state.mcpRead = second.promise;
  await act(async () => first.resolve(Response.json({ servers: [{ name: 'first-srv', kind: 'url', url: 'https://first.invalid', state: 'connected', tool_count: 1 }] })));
  expect(await screen.findByText('first-srv')).toBeTruthy();
  expect(f.mcpSignals).toHaveLength(3);
  await act(async () => second.resolve(Response.json({ servers: [{ name: 'second-srv', kind: 'url', url: 'https://second.invalid', state: 'connected', tool_count: 2 }] })));
  expect(await screen.findByText('second-srv')).toBeTruthy();
  expect(f.mcpSignals).toHaveLength(3);
});

it('applies async MCP updates on top of live server-reloaded state and isolates in-flight writes across project switches', async () => {
  const f = mountAssistant('mcp', []), user = userEvent.setup();
  await screen.findByText('서버가 없습니다. 아래 프리셋이나 직접 추가를 쓰세요.');

  await user.click(screen.getByRole('button', { name: '웹 페이지 읽기' }));
  await screen.findByRole('button', { name: /fetch.*uvx/ });

  const searchPost = deferred<Response>();
  f.state.post = searchPost.promise;
  await user.click(screen.getByRole('button', { name: '웹 검색' }));

  const refreshed = deferred<Response>();
  f.state.mcpRead = refreshed.promise;
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  await act(async () => refreshed.resolve(Response.json({ servers: [
    { name: 'fetch', kind: 'command', command: ['uvx', 'mcp-server-fetch'], tools: ['fetch'], state: 'connected', tool_count: 1 },
    { name: 'notes', kind: 'url', url: 'https://notes.invalid', tools: ['read'], state: 'connected', tool_count: 2 },
  ] })));
  f.state.mcpRead = null;
  await screen.findByText('notes');

  await act(async () => searchPost.resolve(Response.json({})));
  f.state.post = null;
  await screen.findByRole('button', { name: /search.*duckduckgo/ });
  const table = within(screen.getByRole('grid', { name: 'MCP' }));
  const fetchRow = table.getAllByRole('row').find(row => row.textContent?.includes('fetch'))!;
  expect(within(fetchRow).getByText('연결됨')).toBeTruthy();
  expect(within(fetchRow).queryByText('대기')).toBeNull();
  expect(table.getByText('notes')).toBeTruthy();

  const stalePost = deferred<Response>();
  f.state.post = stalePost.promise;
  await user.click(screen.getByRole('button', { name: 'GitHub' }));

  const betaRead = deferred<Response>();
  f.state.mcpRead = betaRead.promise;
  const betaBase = base('B');
  betaBase.sources[0].current = true;
  betaBase.sources[0].snapshot = { engine: { state: 'stopped' } };
  act(() => f.store.base(betaBase));
  await screen.findByText('불러오는 중…');
  expect(screen.queryByText('notes')).toBeNull();
  expect(screen.queryByRole('button', { name: /search.*duckduckgo/ })).toBeNull();
  expect(screen.getByRole('button', { name: '웹 페이지 읽기' }).hasAttribute('disabled')).toBe(true);

  await act(async () => stalePost.resolve(Response.json({})));
  f.state.post = null;
  expect(screen.getByText('불러오는 중…')).toBeTruthy();
  expect(screen.queryByText('github')).toBeNull();

  await act(async () => betaRead.resolve(Response.json({ servers: [
    { name: 'beta-srv', kind: 'url', url: 'https://beta.invalid', state: 'connected', tool_count: 1 },
  ] })));
  await screen.findByText('beta-srv');

  const alphaAgain = deferred<Response>();
  f.state.mcpRead = alphaAgain.promise;
  const alphaBase = base('A');
  alphaBase.sources[0].snapshot = { engine: { state: 'stopped' } };
  act(() => f.store.base(alphaBase));
  await screen.findByText('불러오는 중…');
  expect(screen.queryByRole('button', { name: /search.*duckduckgo/ })).toBeNull();
  await act(async () => alphaAgain.resolve(Response.json({ servers: [
    { name: 'alpha-fresh', kind: 'url', url: 'https://alpha.invalid', state: 'connected', tool_count: 1 },
  ] })));
  await screen.findByText('alpha-fresh');
});

it('trims custom MCP url and command payloads identically to validation', async () => {
  const f = mountAssistant('mcp', []), user = userEvent.setup();
  await screen.findByText('서버가 없습니다. 아래 프리셋이나 직접 추가를 쓰세요.');
  await user.click(screen.getByText('직접 추가'));
  const custom = within(screen.getByText('직접 추가').closest('details')!);
  f.calls.length = 0;

  fireEvent.change(custom.getByLabelText('이름'), { target: { value: 'docs' } });
  fireEvent.change(custom.getByLabelText('또는 HTTPS URL'), { target: { value: '  https://docs.invalid/mcp  ' } });
  await screen.findByText('docs');
  expect(f.calls[0]).toEqual({ path: '/mcp/add', method: 'POST', body: { name: 'docs', command: '', url: 'https://docs.invalid/mcp', token: '', tools: '' } });

  fireEvent.change(custom.getByLabelText('이름'), { target: { value: 'runner' } });
  fireEvent.change(custom.getByLabelText('명령 (공백으로 구분)'), { target: { value: '  uvx fetch  ' } });
  fireEvent.change(custom.getByLabelText('또는 HTTPS URL'), { target: { value: '   ' } });
  await screen.findByText('runner');
  expect(f.calls[1]).toEqual({ path: '/mcp/add', method: 'POST', body: { name: 'runner', command: 'uvx fetch', url: '', token: '', tools: '' } });
});

it('serializes queued custom MCP add after an in-flight preset, flushes on unmount, and clears dirty when GitHub PAT is erased', async () => {
  function ReloadTrigger() {
    const reload = useReload();
    return <button onClick={() => { void reload.leave({ language: 'en' }); }}>switch language</button>;
  }
  const f = mountAssistant('mcp', [], undefined, [{ id: 'reload', tab: 'mcp', order: 99, needsServerSettings: false, Component: ReloadTrigger }]);
  const user = userEvent.setup();
  await screen.findByText('서버가 없습니다. 아래 프리셋이나 직접 추가를 쓰세요.');
  await user.click(screen.getByText('직접 추가'));
  const custom = within(screen.getByText('직접 추가').closest('details')!);
  f.calls.length = 0;

  // Queue valid custom add, then start a preset whose response stays held past the 0.5s debounce.
  vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout'] });
  fireEvent.change(custom.getByLabelText('이름'), { target: { value: 'notes' } });
  fireEvent.change(custom.getByLabelText('명령 (공백으로 구분)'), { target: { value: 'notes server' } });
  const presetHeld = deferred<Response>(); f.state.post = presetHeld.promise;
  press(screen.getByRole('button', { name: '웹 페이지 읽기' }));
  expect(f.calls).toEqual([{ path: '/mcp/add', method: 'POST', body: { preset: 'fetch' } }]);
  act(() => { vi.advanceTimersByTime(500); });
  expect(f.calls).toHaveLength(1);
  f.state.post = null;
  vi.useRealTimers();
  await act(async () => presetHeld.resolve(Response.json({})));
  await screen.findByText('notes');
  expect(f.calls).toHaveLength(2);
  expect(f.calls[1].body).toMatchObject({ name: 'notes', command: 'notes server' });

  // Erasing GitHub PAT back to empty leaves no dirty draft on reload.
  fireEvent.change(screen.getByLabelText('GitHub PAT'), { target: { value: 'pat' } });
  fireEvent.change(screen.getByLabelText('GitHub PAT'), { target: { value: '' } });
  await user.click(screen.getByRole('button', { name: 'switch language' }));
  await waitFor(() => expect(f.calls.some(call => call.path === '/settings/language')).toBe(true));
  expect(screen.queryByRole('dialog', { name: '언어 변경' })).toBeNull();

  // Leaving the screen before 0.5s flushes the pending custom MCP add.
  fireEvent.change(custom.getByLabelText('이름'), { target: { value: 'leave-save' } });
  fireEvent.change(custom.getByLabelText('명령 (공백으로 구분)'), { target: { value: 'leave cmd' } });
  f.unmount();
  await waitFor(() => expect(f.calls.some(call => call.path === '/mcp/add' && (call.body as Record<string, string>).name === 'leave-save')).toBe(true));
});

it('preserves a newer GitHub PAT draft when retrying an older failed GitHub preset add', async () => {
  const f = mountAssistant('mcp', []), user = userEvent.setup();
  await screen.findByText('서버가 없습니다. 아래 프리셋이나 직접 추가를 쓰세요.');
  const pat = screen.getByLabelText('GitHub PAT') as HTMLInputElement;
  f.calls.length = 0;

  f.state.status = 500;
  fireEvent.change(pat, { target: { value: 'bad-pat' } });
  await user.click(screen.getByRole('button', { name: 'GitHub' }));
  await screen.findByText('save refused');

  // Edit the PAT to a newer unsent value, then click retry for the failed 'bad-pat' request.
  fireEvent.change(pat, { target: { value: 'new-pat' } });
  f.state.status = 200;
  await user.click(screen.getByRole('button', { name: '다시 시도' }));
  await screen.findByText('github');
  expect(f.calls).toEqual([
    { path: '/mcp/add', method: 'POST', body: { preset: 'github', token: 'bad-pat' } },
    { path: '/mcp/add', method: 'POST', body: { preset: 'github', token: 'bad-pat' } },
  ]);
  expect(pat.value).toBe('new-pat');
});
