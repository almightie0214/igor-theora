import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it, vi } from 'vitest';
import { deferred } from '../../data/test-helpers';
import { useReload } from '../../header/ReloadBoundary';
import { mountAssistant } from './test-helpers';
import { commandTarget, ruleTarget } from './rules';

afterEach(() => { vi.useRealTimers(); });
const profileArea = () => within(document.getElementById('assistant-profile')!);
const ruleArea = () => within(document.getElementById('assistant-rules')!);
async function ready() {
  const f = mountAssistant(); await screen.findByRole('textbox', { name: '이름' });
  await waitFor(() => expect(f.calls.some(call => call.path === '/api/mcp')).toBe(true));
  f.calls.length = 0; return f;
}

it('autosaves profile name on Enter/blur, scope and threshold immediately without timers or save/cancel buttons, and preserves drafts across SSE and tabs', async () => {
  const f = await ready(), user = userEvent.setup();
  expect(profileArea().queryByRole('button', { name: '저장' })).toBeNull();
  expect(profileArea().queryByRole('button', { name: '취소' })).toBeNull();

  const name = screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement;
  vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout'] });
  fireEvent.change(name, { target: { value: '나래 <&' } });
  act(() => { vi.advanceTimersByTime(1000); });
  expect(f.calls).toHaveLength(0);
  vi.useRealTimers();
  await user.click(within(screen.getByRole('navigation', { name: '설정 메뉴' })).getByRole('link', { name: 'MCP' }));
  await user.click(within(screen.getByRole('navigation', { name: '설정 메뉴' })).getByRole('link', { name: '대화' }));
  expect(name.value).toBe('나래 <&');
  expect(f.calls.filter(call => call.method === 'POST')).toHaveLength(0);
  f.calls.length = 0;

  fireEvent.keyDown(name, { key: 'Enter' });
  await waitFor(() => expect(f.calls).toHaveLength(1));
  expect(f.calls[0]).toEqual({ path: '/settings/assistant', method: 'POST', body: { name: '나래 <&', mode: 'sandbox', folders: [], detect_threshold: 0.65, revision: 'r0' } });
  // Blur right after Enter must not send a duplicate write.
  fireEvent.blur(name);
  expect(f.calls).toHaveLength(1);

  // Relative folder is rejected with a reason and never written.
  const folder = screen.getByRole('textbox', { name: '폴더 경로 붙여넣기 (예: D:\\문서\\메모)' });
  fireEvent.change(folder, { target: { value: 'relative/path' } });
  await user.click(profileArea().getByRole('button', { name: '추가' }));
  expect(profileArea().getByText('작업 폴더는 중복 없는 절대 경로로 입력하세요.')).toBeTruthy();
  expect(f.calls).toHaveLength(1);

  // Valid folder, mode, and threshold each save immediately without timers or save buttons.
  fireEvent.change(folder, { target: { value: 'C:\\notes' } });
  await user.click(profileArea().getByRole('button', { name: '추가' }));
  expect(f.calls).toHaveLength(2);
  expect(f.calls[1].body).toEqual({ name: '나래 <&', mode: 'sandbox', folders: ['C:\\notes'], detect_threshold: 0.65, revision: 'r0x' });

  await user.click(screen.getByRole('button', { name: /새 대화 기본 범위/ }));
  await user.click(await screen.findByRole('option', { name: '자유 모드' }));
  expect(f.calls).toHaveLength(3);
  expect(f.calls[2].body).toEqual({ name: '나래 <&', mode: 'unrestricted', folders: ['C:\\notes'], detect_threshold: 0.65, revision: 'r0xx' });

  // Threshold slider commits immediately on End and keeps focus across SSE.
  const slider = screen.getByRole('slider', { name: '외부 글 경계' });
  slider.focus(); await user.keyboard('{End}');
  act(() => f.store.rows({ source: 'A', tasks: [] }));
  expect(document.activeElement).toBe(slider);
  expect(f.calls).toHaveLength(4);
  expect(f.calls[3].body).toEqual({ name: '나래 <&', mode: 'unrestricted', folders: ['C:\\notes'], detect_threshold: 0.95, revision: 'r0xxx' });

  // Reopening displays the saved values.
  f.unmount();
  mountAssistant('chat', undefined, f.state.data.assistant as Parameters<typeof mountAssistant>[2]);
  expect((await screen.findByRole('textbox', { name: '이름' }) as HTMLInputElement).value).toBe('나래 <&');
  expect((profileArea().getByRole('textbox', { name: '작업 폴더' }) as HTMLInputElement).value).toBe('C:\\notes');
  expect(screen.getByRole('slider', { name: '외부 글 경계' }).getAttribute('aria-valuetext')).toBe('느슨');
});

it.each([undefined, null])('normalizes an omitted name and folders=%s before editing or saving', async folders => {
  const f = mountAssistant('chat', undefined, { avatar: '', mode: 'sandbox', folders, detect_threshold: 0.8, rules: null }), user = userEvent.setup();
  const name = await screen.findByRole('textbox', { name: '이름' }) as HTMLInputElement;
  expect(name.value).toBe('');
  f.calls.length = 0;
  const slider = screen.getByRole('slider', { name: '외부 글 경계' }); slider.focus(); await user.keyboard('{End}');
  await waitFor(() => expect(f.calls.filter(call => call.method === 'POST')).toHaveLength(1));
  expect(name.value).toBe('');
  expect(f.calls.find(call => call.method === 'POST')?.body).toMatchObject({ name: '', folders: [], detect_threshold: 0.95 });
  fireEvent.change(screen.getByRole('textbox', { name: '폴더 경로 붙여넣기 (예: D:\\문서\\메모)' }), { target: { value: 'C:/notes' } });
  await user.click(profileArea().getByRole('button', { name: '추가' }));
  expect((profileArea().getByRole('textbox', { name: '작업 폴더' }) as HTMLInputElement).value).toBe('C:/notes');
  await waitFor(() => expect(f.calls.filter(call => call.method === 'POST')).toHaveLength(2));
  expect(f.calls.filter(call => call.method === 'POST')[1].body).toMatchObject({ name: '', folders: ['C:/notes'], detect_threshold: 0.95 });
  expect(name.value).toBe('');
});

it.each([400, 500])('profile failure %s reverts to the saved value and supports one-request retry', async status => {
  const f = await ready(), user = userEvent.setup(); f.state.status = status;
  const name = screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement;
  fireEvent.change(name, { target: { value: 'keep this' } });
  fireEvent.blur(name);
  await profileArea().findByText('save refused');
  expect(name.value).toBe('');
  expect(f.calls).toHaveLength(1);
  f.state.status = 200;
  await user.click(profileArea().getByRole('button', { name: '다시 시도' }));
  await waitFor(() => expect(f.calls).toHaveLength(2));
  expect(f.calls.every(call => call.method === 'POST')).toBe(true);
  expect(name.value).toBe('keep this');
});

it('conflicts reload the authoritative profile instead of retrying an outdated revision', async () => {
  const f = await ready(); f.state.status = 409;
  const name = screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement;
  fireEvent.change(name, { target: { value: 'stale' } });
  fireEvent.keyDown(name, { key: 'Enter' });
  await screen.findByText('설정 파일이 다른 곳에서 바뀌어 다시 불러왔다');
  expect(name.value).toBe('');
  expect(f.calls.map(call => call.method)).toEqual(['POST', 'GET']);
});

it('rule form requires explicit button confirmation, never autosaves on typing/timer/Enter/blur, links revisions, and asks before deletion', async () => {
  const f = await ready(), user = userEvent.setup();
  expect(ruleArea().getByRole('button', { name: '취소' })).toBeTruthy();
  expect(ruleArea().getByRole('button', { name: '규칙 추가' })).toBeTruthy();
  const name = screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement;
  const command = screen.getByRole('textbox', { name: '명령' }) as HTMLInputElement;
  fireEvent.change(name, { target: { value: 'draft' } });

  vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout'] });
  fireEvent.change(command, { target: { value: 'git "my file" status' } });
  fireEvent.keyDown(command, { key: 'Enter' });
  fireEvent.blur(command);
  act(() => { vi.advanceTimersByTime(1000); });
  expect(f.calls).toHaveLength(0);
  vi.useRealTimers();

  await user.click(ruleArea().getByRole('button', { name: '규칙 추가' }));
  await ruleArea().findByText('「git "my file" status」로 시작하는 명령');
  const rule = { kind: 'run', target: ['git', 'my file', 'status'], outside: false, action: 'allow' };
  expect(f.calls[0].body).toEqual({ op: 'add', rule, revision: 'r0' });
  expect(name.value).toBe('draft');
  await user.click(ruleArea().getByRole('button', { name: '삭제' }));
  let dialog = within(await screen.findByRole('dialog')); await user.click(dialog.getByRole('button', { name: '취소' })); expect(f.calls).toHaveLength(1);
  await user.click(ruleArea().getByRole('button', { name: '삭제' })); dialog = within(await screen.findByRole('dialog'));
  await user.click(dialog.getByRole('button', { name: '삭제' }));
  await waitFor(() => expect(ruleArea().queryByText('「git "my file" status」로 시작하는 명령')).toBeNull());
  expect(f.calls[1].body).toEqual({ op: 'delete', rule, revision: 'r0x' });
  fireEvent.keyDown(name, { key: 'Enter' });
  await waitFor(() => expect(f.calls).toHaveLength(3));
  expect(f.calls[2].body).toMatchObject({ name: 'draft', revision: 'r0xx' });
});

it.each(['cancel', 'edit', 'retry'])('failed rule addition keeps saved rows and supports %s', async action => {
  const f = await ready(), user = userEvent.setup(); f.state.status = 500;
  const command = screen.getByRole('textbox', { name: '명령' }) as HTMLInputElement;
  const name = screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement;
  fireEvent.change(command, { target: { value: 'old-command' } });
  fireEvent.change(name, { target: { value: 'profile draft' } });
  await user.click(ruleArea().getByRole('button', { name: '규칙 추가' }));
  await ruleArea().findByText('save refused');
  expect(ruleArea().queryByText('「old-command」로 시작하는 명령')).toBeNull();
  expect(ruleArea().getByRole('button', { name: '다시 시도' })).toBeTruthy();
  expect(command.value).toBe('old-command');
  expect(f.calls).toHaveLength(1); f.state.status = 200;
  if (action === 'retry') await user.click(ruleArea().getByRole('button', { name: '다시 시도' }));
  else {
    if (action === 'cancel') {
      await user.click(ruleArea().getByRole('button', { name: '취소' }));
      expect(command.value).toBe(''); expect(f.calls).toHaveLength(1);
      expect(ruleArea().queryByRole('button', { name: '다시 시도' })).toBeNull();
    }
    fireEvent.change(command, { target: { value: 'new-command' } });
    expect(ruleArea().queryByRole('button', { name: '다시 시도' })).toBeNull();
    await user.click(ruleArea().getByRole('button', { name: '규칙 추가' }));
  }
  const target = action === 'retry' ? 'old-command' : 'new-command';
  await ruleArea().findByText(`「${target}」로 시작하는 명령`);
  expect(f.calls).toHaveLength(2); expect(f.calls[1].body).toMatchObject({ op: 'add', rule: { target: [target] } });
  expect(name.value).toBe('profile draft');
});

it('MCP rules reject incomplete targets on button click without writing and add on button click when valid', async () => {
  const f = await ready(), user = userEvent.setup();
  await user.click(ruleArea().getByRole('button', { name: /종류/ })); await user.click(await screen.findByRole('option', { name: 'MCP 쓰기 도구' }));
  await user.click(ruleArea().getByRole('button', { name: '규칙 추가' }));
  expect(await ruleArea().findByText('MCP 서버와 도구 이름을 골라 주세요.')).toBeTruthy();
  expect(f.calls).toHaveLength(0);
  await user.click(ruleArea().getByRole('button', { name: /MCP 서버/ })); await user.click(await screen.findByRole('option', { name: 'github' }));
  await user.click(ruleArea().getByRole('button', { name: '규칙 추가' }));
  expect(ruleArea().getByText('MCP 서버와 도구 이름을 골라 주세요.')).toBeTruthy();
  expect(f.calls).toHaveLength(0);
  await user.click(ruleArea().getByRole('button', { name: /바로 허락.*어떻게/ })); await user.click(await screen.findByRole('option', { name: '항상 막기' }));
  await user.click(ruleArea().getByRole('button', { name: /읽기 전용 도구/ })); await user.click(await screen.findByRole('option', { name: 'create__issue' }));
  expect(f.calls).toHaveLength(0);
  await user.click(ruleArea().getByRole('button', { name: '규칙 추가' }));
  await ruleArea().findByText('MCP 서버 「github」의 도구 「create__issue」 사용');
  expect(f.calls).toHaveLength(1);
  expect(f.calls[0].body).toEqual({ op: 'add', revision: 'r0', rule: { kind: 'send', target: ['mcp__github__create__issue'], outside: false, action: 'deny' } });
});

it('blocks duplicate name saves while a write is pending', async () => {
  const f = await ready(), held = deferred<Response>(); f.state.post = held.promise;
  const name = screen.getByRole('textbox', { name: '이름' });
  fireEvent.change(name, { target: { value: 'once' } });
  fireEvent.keyDown(name, { key: 'Enter' });
  fireEvent.blur(name);
  expect(f.calls).toHaveLength(1);
  await act(async () => held.resolve(Response.json({ revision: 'r1', previous_revision: 'r0' })));
});

it('preserves a custom threshold until changed and keeps duplicate rules in their original order', async () => {
  const f = await ready(), user = userEvent.setup();
  const rules = [
    { kind: 'run', target: ['alpha'], outside: true, action: 'allow' },
    { kind: 'run', target: ['beta'], outside: false, action: 'ask' },
  ];
  f.state.data.assistant = { name: '', avatar: '', mode: 'sandbox', folders: [], detect_threshold: 0.7, rules };
  act(() => f.store.tables({ project: 'A', tables: ['login'] })); await screen.findByText('직접 지정 (0.7)');
  expect(screen.getByRole('slider', { name: '외부 글 경계' }).getAttribute('aria-valuetext')).toBe('직접 지정 (0.7)');
  f.calls.length = 0;
  const name = screen.getByRole('textbox', { name: '이름' });
  fireEvent.change(name, { target: { value: 'keep-threshold' } });
  fireEvent.keyDown(name, { key: 'Enter' });
  await waitFor(() => expect(f.calls).toHaveLength(1)); expect(f.calls[0].body).toMatchObject({ detect_threshold: 0.7 });
  await user.click(ruleArea().getByRole('button', { name: /일반 실행.*실행 방식/ })); await user.click(await screen.findByRole('option', { name: '보호 상자 밖 실행 요청' }));
  fireEvent.change(screen.getByRole('textbox', { name: '명령' }), { target: { value: 'alpha' } });
  await user.click(ruleArea().getByRole('button', { name: '규칙 추가' }));
  await waitFor(() => expect(f.calls).toHaveLength(2));
  const rows = ruleArea().getAllByRole('row').slice(1);
  expect(rows).toHaveLength(2); expect(rows[0].textContent).toContain('alpha'); expect(rows[1].textContent).toContain('beta');
});

it.each([['git "my file" status', ['git', 'my file', 'status']], ['a "" b', ['a', '', 'b']], ['a\tb', ['a', 'b']]])('command parser handles %s', (text, target) => expect(commandTarget(text as string)).toEqual(target));
it.each(['', '  ', 'git "open'])('invalid command %s never becomes a rule', text => expect(() => commandTarget(text)).toThrow());
it('MCP rule labels preserve tool separators and unknown raw targets', () => {
  expect(ruleTarget({ kind: 'send', target: ['mcp__github__create__issue'], action: 'ask', outside: false })).toBe('MCP 서버 「github」의 도구 「create__issue」 사용');
  expect(ruleTarget({ kind: 'send', target: ['mcp____<send>'], action: 'ask', outside: false })).toBe('mcp____<send>');
});

it('deletes the sorted rule itself and keeps sort order and updated indices for subsequent deletes', async () => {
  const rules = [
    { kind: 'run' as const, target: ['charlie'], outside: false, action: 'allow' as const },
    { kind: 'run' as const, target: ['alpha'], outside: false, action: 'ask' as const },
    { kind: 'run' as const, target: ['bravo'], outside: false, action: 'deny' as const },
  ];
  const f = mountAssistant('chat', undefined, { name: '', avatar: '', mode: 'sandbox', folders: [], detect_threshold: 0.65, rules });
  await screen.findByRole('textbox', { name: '이름' });
  const user = userEvent.setup();
  f.calls.length = 0;

  const sortHead = ruleArea().getByRole('button', { name: '이럴 때' });
  await user.click(sortHead);
  expect(sortHead.closest('th')?.getAttribute('aria-sort')).toBe('ascending');
  const firstVisibleDelete = () => within(ruleArea().getAllByRole('row')[1]).getByRole('button', { name: '삭제' });
  expect(ruleArea().getAllByRole('row')[1].textContent).toContain('alpha');

  await user.click(firstVisibleDelete());
  await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: '삭제' }));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/settings/assistant/rule')).toHaveLength(1));
  expect(f.calls.find(call => call.path === '/settings/assistant/rule')?.body).toMatchObject({ op: 'delete', rule: rules[1] });

  expect(sortHead.closest('th')?.getAttribute('aria-sort')).toBe('ascending');
  expect(ruleArea().getAllByRole('row').slice(1).map(row => row.textContent)).toEqual([
    expect.stringContaining('bravo'),
    expect.stringContaining('charlie'),
  ]);
  await user.click(firstVisibleDelete());
  await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: '삭제' }));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/settings/assistant/rule')).toHaveLength(2));
  expect(f.calls.filter(call => call.path === '/settings/assistant/rule')[1].body).toMatchObject({ op: 'delete', rule: rules[2] });
});

it('deletes a profile folder immediately, never resurrects it on a late read, and reverts on failure with retry', async () => {
  const f = mountAssistant('chat', undefined, { name: 'Narae', avatar: '', mode: 'sandbox', folders: ['C:\\keep', 'C:\\drop'], detect_threshold: 0.65, rules: [] });
  await screen.findByRole('textbox', { name: '이름' });
  const user = userEvent.setup();
  f.calls.length = 0;
  expect(profileArea().getAllByRole('textbox', { name: '작업 폴더' }).map(node => (node as HTMLInputElement).value)).toEqual(['C:\\keep', 'C:\\drop']);

  // Start a settings read before deleting C:\drop, then resolve it after immediate delete.
  const lateRead = deferred<Response>(), heldPost = deferred<Response>();
  f.state.read = lateRead.promise;
  f.state.post = heldPost.promise;
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  const deleteButtons = profileArea().getAllByRole('button', { name: '삭제' });
  await user.click(deleteButtons[1]);
  expect(f.calls.filter(call => call.path === '/settings/assistant')).toHaveLength(1);
  expect(profileArea().getAllByRole('textbox', { name: '작업 폴더' }).map(node => (node as HTMLInputElement).value)).toEqual(['C:\\keep']);

  await act(async () => lateRead.resolve(Response.json({ ...f.state.data, revision: 'r9' })));
  expect(profileArea().getAllByRole('textbox', { name: '작업 폴더' }).map(node => (node as HTMLInputElement).value)).toEqual(['C:\\keep']);

  // Failure reverts to both saved folders and offers retry.
  await act(async () => heldPost.resolve(Response.json({ error: 'delete failed' }, { status: 500 })));
  f.state.post = null;
  await profileArea().findByText('delete failed');
  expect(profileArea().getAllByRole('textbox', { name: '작업 폴더' }).map(node => (node as HTMLInputElement).value)).toEqual(['C:\\keep', 'C:\\drop']);
  await user.click(profileArea().getByRole('button', { name: '다시 시도' }));
  await waitFor(() => expect(profileArea().getAllByRole('textbox', { name: '작업 폴더' })).toHaveLength(1));
});

it('does not swallow name errors on in-flight edits, keeps saved avatar name on invalid whitespace, and clears dirty on reverted name and closed failed rule delete', async () => {
  function ReloadTrigger() {
    const reload = useReload();
    return <button onClick={() => { void reload.leave({ language: 'en' }); }}>switch language</button>;
  }
  const rules = [{ kind: 'run' as const, target: ['alpha'], outside: false, action: 'allow' as const }];
  const f = mountAssistant('chat', undefined, { name: '기존이름', avatar: '', mode: 'sandbox', folders: [], detect_threshold: 0.65, rules }, [
    { id: 'reload', tab: 'chat', order: 99, Component: ReloadTrigger },
  ]);
  const user = userEvent.setup();
  const name = await screen.findByRole('textbox', { name: '이름' }) as HTMLInputElement;
  f.calls.length = 0;

  // Invalid whitespace-only name must reject without overwriting saved avatar name ("기존이름").
  fireEvent.change(name, { target: { value: '   ' } });
  fireEvent.keyDown(name, { key: 'Enter' });
  expect(profileArea().getByText('이름은 공백이 아닌 1~20자여야 합니다.')).toBeTruthy();
  expect(profileArea().getByLabelText('기존이름')).toBeTruthy();
  expect(f.calls).toHaveLength(0);

  // In-flight whitespace-padded name edited to trimmed name must not swallow failure.
  const held = deferred<Response>(); f.state.post = held.promise;
  fireEvent.change(name, { target: { value: ' 나래 ' } });
  fireEvent.keyDown(name, { key: 'Enter' });
  expect(f.calls.filter(call => call.path === '/settings/assistant')).toHaveLength(1);
  fireEvent.change(name, { target: { value: '나래' } });
  fireEvent.blur(name);
  f.state.post = null; f.state.status = 500;
  await act(async () => held.resolve(Response.json({ error: 'first failed' }, { status: 500 })));
  await profileArea().findByText('save refused');
  expect(profileArea().getByRole('button', { name: '다시 시도' })).toBeTruthy();

  // Reverting name back to saved '기존이름' (or committing whitespace-padded saved name) clears dirty; failed rule delete closed in dialog leaves no orphan SaveEntry.
  fireEvent.change(name, { target: { value: ' 기존이름 ' } });
  fireEvent.blur(name);
  expect(name.value).toBe('기존이름');
  await user.click(ruleArea().getByRole('button', { name: '삭제' }));
  const dialog = within(await screen.findByRole('dialog'));
  await user.click(dialog.getByRole('button', { name: '삭제' }));
  await dialog.findByText('save refused');
  await user.click(dialog.getByRole('button', { name: '취소' }));
  f.state.status = 200;
  await user.click(screen.getByRole('button', { name: 'switch language' }));
  await waitFor(() => expect(f.calls.some(call => call.path === '/settings/language')).toBe(true));
  expect(screen.queryByRole('dialog', { name: '언어 변경' })).toBeNull();
});

it('preserves and queues reverting assistant name back to saved value while an earlier rename is in flight', async () => {
  const f = mountAssistant('chat', undefined, { name: '기존이름', avatar: '', mode: 'sandbox', folders: [], detect_threshold: 0.65, rules: [] });
  const name = await screen.findByRole('textbox', { name: '이름' }) as HTMLInputElement;
  f.calls.length = 0;

  // Start saving '새이름'; while in flight, revert back to '기존이름' and commit via Enter.
  const held = deferred<Response>(); f.state.post = held.promise;
  fireEvent.change(name, { target: { value: '새이름' } });
  fireEvent.keyDown(name, { key: 'Enter' });
  expect(f.calls.filter(call => call.path === '/settings/assistant')).toHaveLength(1);
  fireEvent.change(name, { target: { value: '기존이름' } });
  expect(name.value).toBe('기존이름');
  fireEvent.keyDown(name, { key: 'Enter' });
  f.state.post = null;
  f.state.data.revision = 'r1';
  await act(async () => held.resolve(Response.json({ previous_revision: 'r0', revision: 'r1' })));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/settings/assistant')).toHaveLength(2));
  expect(f.calls.filter(call => call.path === '/settings/assistant')[1].body).toMatchObject({ name: '기존이름', revision: 'r1' });
  expect(name.value).toBe('기존이름');

  // After a failed rename clears the draft, editing during an in-flight retry must survive retry success.
  const user = userEvent.setup();
  f.state.status = 500;
  fireEvent.change(name, { target: { value: '실패이름' } });
  fireEvent.keyDown(name, { key: 'Enter' });
  await profileArea().findByText('save refused');
  expect(name.value).toBe('기존이름');
  const retryHeld = deferred<Response>(); f.state.post = retryHeld.promise; f.state.status = 200;
  await user.click(profileArea().getByRole('button', { name: '다시 시도' }));
  fireEvent.change(name, { target: { value: '새작성중' } });
  f.state.post = null;
  f.state.data.revision = 'r2';
  await act(async () => retryHeld.resolve(Response.json({ previous_revision: 'r1x', revision: 'r2' })));
  await waitFor(() => expect(profileArea().queryByText('save refused')).toBeNull());
  expect(name.value).toBe('새작성중');
});

it('reattaches generation when re-committing an identical in-flight assistant name so 500 reverts and 200 clears dirty', async () => {
  function ReloadTrigger() {
    const reload = useReload();
    return <button onClick={() => { void reload.leave({ language: 'en' }); }}>switch language</button>;
  }
  const f = mountAssistant('chat', undefined, { name: '기존이름', avatar: '', mode: 'sandbox', folders: [], detect_threshold: 0.65, rules: [] }, [
    { id: 'reload', tab: 'chat', order: 99, Component: ReloadTrigger },
  ]);
  const user = userEvent.setup();
  const name = await screen.findByRole('textbox', { name: '이름' }) as HTMLInputElement;
  f.calls.length = 0;

  // In-flight '새이름' -> edit to '새이름2' -> back to '새이름' + blur -> 500 reverts to '기존이름' without duplicate POST.
  const heldFail = deferred<Response>(); f.state.post = heldFail.promise;
  fireEvent.change(name, { target: { value: '새이름' } });
  fireEvent.keyDown(name, { key: 'Enter' });
  fireEvent.change(name, { target: { value: '새이름2' } });
  fireEvent.change(name, { target: { value: '새이름' } });
  fireEvent.blur(name);
  expect(f.calls.filter(call => call.path === '/settings/assistant')).toHaveLength(1);
  f.state.post = null;
  await act(async () => heldFail.resolve(Response.json({ error: 'name failed' }, { status: 500 })));
  await profileArea().findByText('name failed');
  expect(name.value).toBe('기존이름');

  // Same re-commit sequence succeeding 200 clears dirty so reload proceeds without confirmation.
  const heldOk = deferred<Response>(); f.state.post = heldOk.promise;
  fireEvent.change(name, { target: { value: '새이름' } });
  fireEvent.keyDown(name, { key: 'Enter' });
  fireEvent.change(name, { target: { value: '새이름2' } });
  fireEvent.change(name, { target: { value: '새이름' } });
  fireEvent.blur(name);
  expect(f.calls.filter(call => call.path === '/settings/assistant')).toHaveLength(2);
  f.state.post = null;
  f.state.data.revision = 'r1';
  await act(async () => heldOk.resolve(Response.json({ previous_revision: 'r0', revision: 'r1' })));
  expect(name.value).toBe('새이름');
  await user.click(screen.getByRole('button', { name: 'switch language' }));
  await waitFor(() => expect(f.calls.some(call => call.path === '/settings/language')).toBe(true));
  expect(screen.queryByRole('dialog', { name: '언어 변경' })).toBeNull();
});

it('commits IME blur in blur-then-compositionend and standalone blur orders without sticking Enter on ProfileName or folder input', async () => {
  const f = await ready();
  const name = screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement;

  // Composing Enter is ignored, while blur->compositionEnd (WebKit order) with unchanged value commits once.
  fireEvent.focus(name);
  fireEvent.compositionStart(name);
  fireEvent.change(name, { target: { value: '나래' } });
  fireEvent.keyDown(name, { key: 'Enter' });
  expect(f.calls.filter(call => call.path === '/settings/assistant')).toHaveLength(0);
  fireEvent.blur(name);
  fireEvent.compositionEnd(name);
  await waitFor(() => expect(f.calls.filter(call => call.path === '/settings/assistant')).toHaveLength(1));
  expect(f.calls.filter(call => call.path === '/settings/assistant')[0].body).toMatchObject({ name: '나래' });

  // WebKit blur->compositionEnd followed by final onChange commits the finalized syllable too.
  fireEvent.focus(name);
  fireEvent.compositionStart(name);
  fireEvent.change(name, { target: { value: '나래' } });
  fireEvent.blur(name);
  fireEvent.compositionEnd(name);
  fireEvent.change(name, { target: { value: '나래별' } });
  await waitFor(() => expect(f.calls.filter(call => call.path === '/settings/assistant')).toHaveLength(2));
  expect(f.calls.filter(call => call.path === '/settings/assistant')[1].body).toMatchObject({ name: '나래별' });

  // Standalone blur without compositionEnd commits immediately and never leaves composing stuck for subsequent Enter.
  fireEvent.focus(name);
  fireEvent.compositionStart(name);
  fireEvent.change(name, { target: { value: '하루' } });
  fireEvent.blur(name);
  await waitFor(() => expect(f.calls.filter(call => call.path === '/settings/assistant')).toHaveLength(3));
  expect(f.calls.filter(call => call.path === '/settings/assistant')[2].body).toMatchObject({ name: '하루' });

  fireEvent.focus(name);
  fireEvent.change(name, { target: { value: '별빛' } });
  fireEvent.keyDown(name, { key: 'Enter' });
  await waitFor(() => expect(f.calls.filter(call => call.path === '/settings/assistant')).toHaveLength(4));
  expect(f.calls.filter(call => call.path === '/settings/assistant')[3].body).toMatchObject({ name: '별빛' });

  // Folder input ({ blur: false }) never saves on blur, yet clears composing on standalone blur so subsequent Enter adds the folder.
  const folder = screen.getByRole('textbox', { name: '폴더 경로 붙여넣기 (예: D:\\문서\\메모)' });
  fireEvent.focus(folder);
  fireEvent.compositionStart(folder);
  fireEvent.change(folder, { target: { value: 'C:\\ime' } });
  fireEvent.keyDown(folder, { key: 'Enter' });
  expect(f.calls.filter(call => call.path === '/settings/assistant')).toHaveLength(4);
  fireEvent.blur(folder);
  expect(f.calls.filter(call => call.path === '/settings/assistant')).toHaveLength(4);
  fireEvent.focus(folder);
  fireEvent.keyDown(folder, { key: 'Enter' });
  await waitFor(() => expect(f.calls.filter(call => call.path === '/settings/assistant')).toHaveLength(5));
  expect(f.calls.filter(call => call.path === '/settings/assistant')[4].body).toMatchObject({ folders: ['C:\\ime'] });
});

it('cancels conflicted assistant scope and threshold saves when reverted to authoritative saved values', async () => {
  const f = await ready(), user = userEvent.setup();
  f.state.status = 409;
  f.state.read = Promise.resolve(Response.json({ error: 'read failed' }, { status: 500 }));

  const scopeButton = () => profileArea().getByRole('button', { name: /새 대화 기본 범위/ });
  await user.click(scopeButton());
  await user.click(await screen.findByRole('option', { name: /자유 모드/ }));
  await profileArea().findByRole('button', { name: '새로고침' });
  expect(scopeButton().textContent).toContain('자유 모드');
  const scopePosts = f.calls.filter(call => call.path === '/settings/assistant').length;
  await user.click(scopeButton());
  await user.click(await screen.findByRole('option', { name: /안전 모드/ }));
  expect(scopeButton().textContent).toContain('안전 모드');
  expect(profileArea().queryByRole('button', { name: '새로고침' })).toBeNull();
  expect(f.calls.filter(call => call.path === '/settings/assistant')).toHaveLength(scopePosts);

  const slider = profileArea().getByRole('slider', { name: '외부 글 경계' }) as HTMLInputElement;
  expect(slider.value).toBe('1');
  slider.focus();
  await user.keyboard('{ArrowLeft}');
  await profileArea().findByRole('button', { name: '새로고침' });
  expect(slider.value).toBe('0');
  const thresholdPosts = f.calls.filter(call => call.path === '/settings/assistant').length;
  await user.keyboard('{ArrowRight}');
  expect(slider.value).toBe('1');
  expect(profileArea().queryByRole('button', { name: '새로고침' })).toBeNull();
  expect(f.calls.filter(call => call.path === '/settings/assistant')).toHaveLength(thresholdPosts);
});
