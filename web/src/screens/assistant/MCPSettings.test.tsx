import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { mountAssistant } from './test-helpers';
import { base, deferred } from '../../data/test-helpers';

it.each([['웹 페이지 읽기', { preset: 'fetch' }], ['웹 검색', { preset: 'search' }], ['GitHub', { preset: 'github', token: 'secret-pat' }]])('MCP preset %s uses one write and reports its next-turn effect', async (name, body) => {
  const f = mountAssistant('mcp', []), user = userEvent.setup();
  await screen.findByText('서버가 없습니다. 아래 프리셋이나 직접 추가를 쓰세요.');
  fireEvent.change(screen.getByLabelText('GitHub PAT'), { target: { value: 'secret-pat' } });
  await user.click(screen.getByText('직접 추가'));
  fireEvent.change(screen.getByRole('textbox', { name: '이름' }), { target: { value: 'custom-draft' } });
  fireEvent.change(screen.getByLabelText('명령 (공백으로 구분)'), { target: { value: 'custom server' } });
  fireEvent.change(screen.getByLabelText('토큰 (선택)'), { target: { value: 'custom-token' } });
  f.calls.length = 0;
  await user.click(screen.getByRole('button', { name: String(name) }));
  await screen.findByText(/다음 설계 턴부터 적용됩니다./);
  expect(f.calls).toEqual([{ path: '/mcp/add', method: 'POST', body }]);
  expect((screen.getByLabelText('GitHub PAT') as HTMLInputElement).value).toBe(name === 'GitHub' ? '' : 'secret-pat');
  expect((screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement).value).toBe('custom-draft');
  expect((screen.getByLabelText('명령 (공백으로 구분)') as HTMLInputElement).value).toBe('custom server');
  expect((screen.getByLabelText('토큰 (선택)') as HTMLInputElement).value).toBe('custom-token');
});
it('MCP custom add preserves inputs on failure, locks all writers and confirms server deletion', async () => {
  const f = mountAssistant('mcp'), user = userEvent.setup();
  await screen.findByText('연결됨'); await user.click(screen.getByText('직접 추가'));
  const values = { '이름': 'notes', '명령 (공백으로 구분)': 'notes server', '또는 HTTPS URL': '', '토큰 (선택)': 'keep-token', '읽기 도구 (공백으로 구분)': 'read list' };
  const custom = within(screen.getByText('직접 추가').closest('details')!);
  fireEvent.change(screen.getByLabelText('GitHub PAT'), { target: { value: 'keep-pat' } });
  for (const [label, value] of Object.entries(values)) fireEvent.change(custom.getByLabelText(label), { target: { value } });
  f.calls.length = 0; f.state.status = 400;
  await user.click(screen.getByRole('button', { name: '추가' })); await screen.findByText('save refused');
  expect((screen.getByLabelText('토큰 (선택)') as HTMLInputElement).value).toBe('keep-token');
  expect(f.calls).toHaveLength(1);
  f.state.status = 200; const held = deferred<Response>(); f.state.post = held.promise;
  await user.click(screen.getByRole('button', { name: '추가' }));
  expect(screen.getByRole('button', { name: '웹 검색' }).hasAttribute('disabled')).toBe(true);
  await user.click(screen.getByRole('button', { name: '웹 검색' })); expect(f.calls).toHaveLength(2);
  await act(async () => held.resolve(Response.json({}))); f.state.post = null;
  await screen.findByText('notes');
  expect(f.calls[1].body).toEqual({ name: 'notes', command: 'notes server', url: '', token: 'keep-token', tools: 'read list' });
  expect((custom.getByRole('textbox', { name: '이름' }) as HTMLInputElement).value).toBe('');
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
it('cancelling a custom MCP registration does not discard a separate GitHub credential draft', async () => {
  const f = mountAssistant('mcp', []), user = userEvent.setup();
  await screen.findByText('서버가 없습니다. 아래 프리셋이나 직접 추가를 쓰세요.');
  await user.click(screen.getByText('직접 추가'));
  fireEvent.change(screen.getByLabelText('GitHub PAT'), { target: { value: 'pending-pat' } });
  fireEvent.change(screen.getByRole('textbox', { name: '이름' }), { target: { value: 'cancel-this' } });
  f.calls.length = 0;
  await user.click(screen.getByRole('button', { name: '취소' }));
  expect((screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement).value).toBe('');
  expect((screen.getByLabelText('GitHub PAT') as HTMLInputElement).value).toBe('pending-pat');
  expect(f.calls).toHaveLength(0);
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
  // The list read fails first, so the screen has no data to stand on.
  f.state.mcpStatus = 500;
  f.state.mcpRead = null;
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  await screen.findByRole('alert');
  expect(screen.getByText('조회 실패')).toBeTruthy();
  // A second signal starts the retry round; the failure must stay visible for its whole duration.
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

  // 1) Optimistic add creates write=1 with fetch(pending).
  await user.click(screen.getByRole('button', { name: '웹 페이지 읽기' }));
  await screen.findByRole('button', { name: /fetch.*uvx/ });

  // 2) Start a second POST (search) and hold it; while it is in flight, a login SSE re-read settles connected fetch + notes.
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

  // 3) Resolving the pre-refresh POST closure must apply on top of the live server-reloaded list, keeping notes and connected fetch.
  await act(async () => searchPost.resolve(Response.json({})));
  f.state.post = null;
  await screen.findByRole('button', { name: /search.*duckduckgo/ });
  const table = within(screen.getByRole('grid', { name: 'MCP' }));
  const fetchRow = table.getAllByRole('row').find(row => row.textContent?.includes('fetch'))!;
  expect(within(fetchRow).getByText('연결됨')).toBeTruthy();
  expect(within(fetchRow).queryByText('대기')).toBeNull();
  expect(table.getByText('notes')).toBeTruthy();

  // 4) Start a POST on project A, switch currentProject to B while B's initial read is in flight, then finish A's POST before B's read resolves.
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

  // Project A's stale POST completing must not increment B's write counter or discard B's incoming initial /api/mcp response.
  await act(async () => stalePost.resolve(Response.json({})));
  f.state.post = null;
  expect(screen.getByText('불러오는 중…')).toBeTruthy();
  expect(screen.queryByText('github')).toBeNull();

  await act(async () => betaRead.resolve(Response.json({ servers: [
    { name: 'beta-srv', kind: 'url', url: 'https://beta.invalid', state: 'connected', tool_count: 1 },
  ] })));
  await screen.findByText('beta-srv');

  // 5) Returning to project A starts a fresh read without reviving previous visit rows.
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
