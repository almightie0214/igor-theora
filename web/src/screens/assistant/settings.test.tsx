import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it } from 'vitest';
import { deferred } from '../../data/test-helpers';
import { mountAssistant } from './test-helpers';
import { commandTarget, ruleTarget } from './rules';

const profileArea = () => within(document.getElementById('assistant-profile')!);
const ruleArea = () => within(document.getElementById('assistant-rules')!);
async function ready() {
  const f = mountAssistant(); await screen.findByRole('textbox', { name: '이름' });
  await waitFor(() => expect(f.calls.some(call => call.path === '/api/mcp')).toBe(true));
  f.calls.length = 0; return f;
}
it('profile form confirms all values once and preserves the draft, focus and custom threshold across SSE and tabs', async () => {
  const f = await ready(), user = userEvent.setup();
  fireEvent.change(screen.getByRole('textbox', { name: '이름' }), { target: { value: '나래 <&' } });
  const folder = screen.getByRole('textbox', { name: '폴더 경로 붙여넣기 (예: D:\\문서\\메모)' });
  fireEvent.change(folder, { target: { value: 'C:\\notes' } }); await user.click(profileArea().getByRole('button', { name: '추가' }));
  await user.click(screen.getByRole('button', { name: /새 대화 기본 범위/ })); await user.click(await screen.findByRole('option', { name: '자유 모드' }));
  const slider = screen.getByRole('slider', { name: '외부 글 경계' }); slider.focus(); await user.keyboard('{End}');
  act(() => f.store.rows({ source: 'A', tasks: [] })); expect(document.activeElement).toBe(slider);
  act(() => f.store.tables({ project: 'A', tables: ['events'] }));
  await user.click(within(screen.getByRole('navigation', { name: '설정 메뉴' })).getByRole('link', { name: 'MCP' })); await user.click(within(screen.getByRole('navigation', { name: '설정 메뉴' })).getByRole('link', { name: '대화' }));
  expect((screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement).value).toBe('나래 <&');
  f.calls.length = 0;
  await user.click(profileArea().getByRole('button', { name: '저장' }));
  await waitFor(() => expect(f.calls).toHaveLength(1));
  expect(f.calls[0]).toEqual({ path: '/settings/assistant', method: 'POST', body: { name: '나래 <&', mode: 'unrestricted', folders: ['C:\\notes'], detect_threshold: 0.95, revision: 'r0' } });
  fireEvent.change(screen.getByRole('textbox', { name: '이름' }), { target: { value: 'cancel me' } });
  await user.click(profileArea().getByRole('button', { name: '취소' }));
  expect((screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement).value).toBe('나래 <&');
});
it.each([undefined, null])('normalizes an omitted name and folders=%s before editing or saving', async folders => {
  const f = mountAssistant('chat', undefined, { avatar: '', mode: 'sandbox', folders, detect_threshold: 0.8, rules: null }), user = userEvent.setup();
  const name = await screen.findByRole('textbox', { name: '이름' }) as HTMLInputElement;
  expect(name.value).toBe('');
  const slider = screen.getByRole('slider', { name: '외부 글 경계' }); slider.focus(); await user.keyboard('{End}');
  f.calls.length = 0;
  const save = profileArea().getByRole('button', { name: '저장' }); await user.click(save);
  await waitFor(() => expect(f.calls.filter(call => call.method === 'POST')).toHaveLength(1));
  await waitFor(() => expect(save.hasAttribute('disabled')).toBe(false));
  expect(name.value).toBe('');
  expect(f.calls.find(call => call.method === 'POST')?.body).toMatchObject({ name: '', folders: [], detect_threshold: 0.95 });
  fireEvent.change(screen.getByRole('textbox', { name: '폴더 경로 붙여넣기 (예: D:\\문서\\메모)' }), { target: { value: 'C:/notes' } });
  await user.click(profileArea().getByRole('button', { name: '추가' }));
  expect((profileArea().getByRole('textbox', { name: '작업 폴더' }) as HTMLInputElement).value).toBe('C:/notes');
  await user.click(save);
  await waitFor(() => expect(f.calls.filter(call => call.method === 'POST')).toHaveLength(2));
  expect(f.calls.filter(call => call.method === 'POST')[1].body).toMatchObject({ name: '', folders: ['C:/notes'], detect_threshold: 0.95 });
  await waitFor(() => expect(save.hasAttribute('disabled')).toBe(false)); expect(name.value).toBe('');
});
it.each([400, 500])('profile failure %s preserves input and supports one-request retry', async status => {
  const f = await ready(), user = userEvent.setup(); f.state.status = status;
  fireEvent.change(screen.getByRole('textbox', { name: '이름' }), { target: { value: 'keep this' } });
  await user.click(profileArea().getByRole('button', { name: '저장' })); await screen.findByText('save refused');
  expect((screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement).value).toBe('keep this');
  expect(f.calls).toHaveLength(1); f.state.status = 200;
  await user.click(screen.getByRole('button', { name: '다시 시도' }));
  await waitFor(() => expect(f.calls).toHaveLength(2)); expect(f.calls.every(call => call.method === 'POST')).toBe(true);
});
it('conflicts reload the authoritative profile instead of retrying an outdated revision', async () => {
  const f = await ready(), user = userEvent.setup(); f.state.status = 409;
  fireEvent.change(screen.getByRole('textbox', { name: '이름' }), { target: { value: 'stale' } });
  await user.click(profileArea().getByRole('button', { name: '저장' }));
  await screen.findByText('설정 파일이 다른 곳에서 바뀌어 다시 불러왔다');
  expect((screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement).value).toBe('');
  expect(f.calls.map(call => call.method)).toEqual(['POST', 'GET']);
});
it('rule add/delete links revisions without replacing other profile edits and asks before deletion', async () => {
  const f = await ready(), user = userEvent.setup();
  fireEvent.change(screen.getByRole('textbox', { name: '이름' }), { target: { value: 'draft' } });
  fireEvent.change(screen.getByRole('textbox', { name: '명령' }), { target: { value: 'git "my file" status' } });
  await user.click(ruleArea().getByRole('button', { name: '규칙 추가' }));
  await ruleArea().findByText('「git "my file" status」로 시작하는 명령');
  const rule = { kind: 'run', target: ['git', 'my file', 'status'], outside: false, action: 'allow' };
  expect(f.calls[0].body).toEqual({ op: 'add', rule, revision: 'r0' });
  expect((screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement).value).toBe('draft');
  await user.click(ruleArea().getByRole('button', { name: '삭제' }));
  let dialog = within(await screen.findByRole('dialog')); await user.click(dialog.getByRole('button', { name: '취소' })); expect(f.calls).toHaveLength(1);
  await user.click(ruleArea().getByRole('button', { name: '삭제' })); dialog = within(await screen.findByRole('dialog'));
  await user.click(dialog.getByRole('button', { name: '삭제' }));
  await waitFor(() => expect(ruleArea().queryByText('「git "my file" status」로 시작하는 명령')).toBeNull());
  expect(f.calls[1].body).toEqual({ op: 'delete', rule, revision: 'r0x' });
  await user.click(profileArea().getByRole('button', { name: '저장' }));
  await waitFor(() => expect(f.calls).toHaveLength(3)); expect(f.calls[2].body).toMatchObject({ name: 'draft', revision: 'r0xx' });
});
it.each(['cancel', 'edit', 'retry'])('failed rule addition follows its form lifecycle on %s', async action => {
  const f = await ready(), user = userEvent.setup(); f.state.status = 500;
  const command = screen.getByRole('textbox', { name: '명령' }) as HTMLInputElement;
  fireEvent.change(command, { target: { value: 'old-command' } });
  fireEvent.change(screen.getByRole('textbox', { name: '이름' }), { target: { value: 'profile draft' } });
  await user.click(ruleArea().getByRole('button', { name: '규칙 추가' }));
  await ruleArea().findByText('save refused'); expect(ruleArea().getByRole('button', { name: '다시 시도' })).toBeTruthy();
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
  expect((screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement).value).toBe('profile draft');
});
it('MCP rules support server tools and reject incomplete targets without writing', async () => {
  const f = await ready(), user = userEvent.setup();
  await user.click(ruleArea().getByRole('button', { name: /종류/ })); await user.click(await screen.findByRole('option', { name: 'MCP 쓰기 도구' }));
  await user.click(ruleArea().getByRole('button', { name: '규칙 추가' })); await screen.findByText('MCP 서버와 도구 이름을 골라 주세요.'); expect(f.calls).toHaveLength(0);
  await user.click(ruleArea().getByRole('button', { name: /MCP 서버/ })); await user.click(await screen.findByRole('option', { name: 'github' }));
  await user.click(ruleArea().getByRole('button', { name: /읽기 전용 도구/ })); await user.click(await screen.findByRole('option', { name: 'create__issue' }));
  await user.click(ruleArea().getByRole('button', { name: /바로 허락.*어떻게/ })); await user.click(await screen.findByRole('option', { name: '항상 막기' }));
  await user.click(ruleArea().getByRole('button', { name: '규칙 추가' }));
  await ruleArea().findByText('MCP 서버 「github」의 도구 「create__issue」 사용');
  expect(f.calls[0].body).toEqual({ op: 'add', revision: 'r0', rule: { kind: 'send', target: ['mcp__github__create__issue'], outside: false, action: 'deny' } });
});
it('blocks duplicate profile saves while a write is pending', async () => {
  const f = await ready(), user = userEvent.setup(), held = deferred<Response>(); f.state.post = held.promise;
  const save = profileArea().getByRole('button', { name: '저장' }); await user.click(save); await user.click(save);
  expect(f.calls).toHaveLength(1);
  await act(async () => held.resolve(Response.json({ revision: 'r1', previous_revision: 'r0' })));
});
it('preserves a custom threshold until the user actually changes it and keeps duplicate rules in their original order', async () => {
  const f = await ready(), user = userEvent.setup();
  const rules = [
    { kind: 'run', target: ['alpha'], outside: true, action: 'allow' },
    { kind: 'run', target: ['beta'], outside: false, action: 'ask' },
  ];
  f.state.data.assistant = { name: '', avatar: '', mode: 'sandbox', folders: [], detect_threshold: 0.7, rules };
  act(() => f.store.tables({ project: 'A', tables: ['login'] })); await screen.findByText('직접 지정 (0.7)');
  expect(screen.getByRole('slider', { name: '외부 글 경계' }).getAttribute('aria-valuetext')).toBe('직접 지정 (0.7)');
  f.calls.length = 0;
  await user.click(profileArea().getByRole('button', { name: '저장' }));
  await waitFor(() => expect(f.calls).toHaveLength(1)); expect(f.calls[0].body).toMatchObject({ detect_threshold: 0.7 });
  fireEvent.change(screen.getByRole('textbox', { name: '명령' }), { target: { value: 'alpha' } });
  await user.click(ruleArea().getByRole('button', { name: /일반 실행.*실행 방식/ })); await user.click(await screen.findByRole('option', { name: '보호 상자 밖 실행 요청' }));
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

  // Sort by target ascending -> alpha, bravo, charlie.
  const sortHead = ruleArea().getByRole('button', { name: '이럴 때' });
  await user.click(sortHead);
  expect(sortHead.closest('th')?.getAttribute('aria-sort')).toBe('ascending');
  const firstVisibleDelete = () => within(ruleArea().getAllByRole('row')[1]).getByRole('button', { name: '삭제' });
  expect(ruleArea().getAllByRole('row')[1].textContent).toContain('alpha');

  await user.click(firstVisibleDelete());
  await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: '삭제' }));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/settings/assistant/rule')).toHaveLength(1));
  expect(f.calls.find(call => call.path === '/settings/assistant/rule')?.body).toMatchObject({ op: 'delete', rule: rules[1] });

  // Remaining rows stay sorted ascending (bravo, charlie), and deleting the new first row deletes bravo.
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
it('does not resurrect a deleted profile folder row when a late /api/settings response arrives', async () => {
  const f = mountAssistant('chat', undefined, { name: 'Narae', avatar: '', mode: 'sandbox', folders: ['C:\\keep', 'C:\\drop'], detect_threshold: 0.65, rules: [] });
  await screen.findByRole('textbox', { name: '이름' });
  const user = userEvent.setup();
  expect(profileArea().getAllByRole('textbox', { name: '작업 폴더' }).map(node => (node as HTMLInputElement).value)).toEqual(['C:\\keep', 'C:\\drop']);

  // Start a settings read before deleting C:\drop, then resolve it after deletion.
  const lateRead = deferred<Response>();
  f.state.read = lateRead.promise;
  act(() => f.store.tables({ project: 'A', tables: ['login'] }));
  const deleteButtons = profileArea().getAllByRole('button', { name: '삭제' });
  await user.click(deleteButtons[1]);
  expect(profileArea().getAllByRole('textbox', { name: '작업 폴더' }).map(node => (node as HTMLInputElement).value)).toEqual(['C:\\keep']);

  await act(async () => lateRead.resolve(Response.json({ ...f.state.data, revision: 'r9' })));
  expect(profileArea().getAllByRole('textbox', { name: '작업 폴더' }).map(node => (node as HTMLInputElement).value)).toEqual(['C:\\keep']);
});
