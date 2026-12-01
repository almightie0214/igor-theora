import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import { HeaderBarSlot, HeaderToolsProvider } from '../../header/HeaderTools';
import { Shell } from '../../shell/Shell';
import { screenFixture } from './screen-fixture';
import { WorkspaceScreen } from './WorkspaceScreen';

beforeEach(() => { localStorage.clear(); history.replaceState({}, '', '/design/8?source=B&project=A'); window.innerWidth = 1440; });

it.each([false, true])('loads one selected draft, preserves the open reader through rows and submits review/registration once: ready=%s', async ready => {
  const f = screenFixture();
  f.details.B.chat = { id: 8, project: 'B', title: 'Unlinked B', has_draft: true };
  f.details.B.drafts = [{ id: 'D-1', title: 'Plan B', revision: 4, ready,
    body: { summary: 'Summary B', design: 'Full design B', tasks: [{ id: 'one', title: 'Only Task', spec: 'Task definition' }] } }];
  f.setChats([f.details.A.chat, f.details.B.chat]); f.mount(); const user = userEvent.setup();
  expect(await screen.findByText('Summary B')).toBeTruthy();
  expect(f.calls.filter(call => call.path.startsWith('/api/design/'))).toHaveLength(1);
  expect(f.calls.filter(call => call.path.startsWith('/api/goal/'))).toHaveLength(0);
  await user.click(screen.getByRole('button', { name: '초안 전체 보기' }));
  const reader = screen.getByRole('dialog'); expect(reader.textContent).toContain('Full design B');
  act(() => f.store.rows({ source: 'A', inbox: [] })); expect(screen.getByRole('dialog')).toBe(reader);
  await user.keyboard('{Escape}');
  const send = screen.getByRole('button', { name: ready ? '등록' : '독립 검토 요청' });
  await user.click(send); await waitFor(() => expect(f.writes.calls).toHaveLength(1));
  expect(send.hasAttribute('disabled')).toBe(true);
  await user.click(send); expect(f.writes.calls).toHaveLength(1);
  expect(f.writes.calls[0].path).toBe(ready ? '/design/register?project=B' : '/design/send?project=B');
  const body = JSON.parse(String(f.writes.calls[0].init.body));
  if (ready) expect(body).toEqual({ chat: 8, draft: 'D-1', revision: 4 });
  else expect(body).toMatchObject({ chat: 8, text: '초안을 독립 검토해 주세요.', accepts_choices: true });
  await act(async () => f.writes.calls[0].reply({ error: 'rejected' }, 409));
  expect(await screen.findByRole('alert')).toHaveProperty('textContent', 'rejected');
  expect(screen.getByText('Summary B')).toBeTruthy();
  screen.getByRole('button', { name: ready ? '등록' : '독립 검토 요청' }).focus();
  await user.keyboard('{Enter}');
  await waitFor(() => expect(f.writes.calls).toHaveLength(2));
  await act(async () => f.writes.calls[1].reply({ goal: 'planned' }));
  expect(screen.getByRole('button', { name: ready ? '등록' : '독립 검토 요청' }).hasAttribute('disabled')).toBe(true);
});

it.each([['design_ask', 'draft', '초안 작성'], ['design_ask', 'revise', '초안 수정'], ['design_ready', '', '등록 대기'], ['design_stalled', '', '검토 멈춤']])(
  'keeps notification kinds distinct in the actual list: %s/%s', async (kind, ask, label) => {
  history.replaceState({}, '', '/?project=A'); const f = screenFixture();
  f.setChats([{ id: 9, project: 'A', title: 'Draft question', has_draft: true }]);
  f.seed('A', { goals: [], tasks: [], inbox: [{ key: 'notice', kind, ask, chat: 9, title: 'Draft question' }] });
  f.mount();
  const list = screen.getByRole('region', { name: 'Goal 목록' });
  expect(await within(list).findByText(label)).toBeTruthy();
  expect(within(list).getByRole('group', { name: '답이 필요함' }).textContent).toContain('1');
  if (kind !== 'design_ready') expect(within(list).queryByText('등록 대기')).toBeNull();
  if (kind !== 'design_stalled') expect(within(list).queryByText('검토 멈춤')).toBeNull();
});

it('shows 검토 멈춤 ahead of Goal progress and coexisting design_ready or design_ask notices', async () => {
  history.replaceState({}, '', '/?project=A'); const f = screenFixture();
  f.setChats([
    f.details.A.chat,
    { id: 9, project: 'A', title: 'Dual draft', has_draft: true },
  ]);
  f.seed('A', {
    goals: [f.goals['A/g'], f.goals['A/h']],
    tasks: [...f.tasks['A/g'], ...f.tasks['A/h']],
    execution: { available: true, generation: 1 },
    inbox: [
      { key: 'stalled-goal', kind: 'design_stalled', chat: 8, revision: 2, title: 'G-1 · A g' },
      { key: 'ready-goal', kind: 'design_ready', chat: 8, draft: 'D-2', revision: 1, title: 'G-1 · A g' },
      { key: 'ready-draft', kind: 'design_ready', chat: 9, draft: 'D-1', revision: 3, title: 'Dual draft' },
      { key: 'ask-draft', kind: 'design_ask', ask: 'revise', chat: 9, source_turn_id: 5, title: 'Dual draft' },
      { key: 'stalled-draft', kind: 'design_stalled', chat: 9, revision: 2, title: 'Dual draft' },
    ],
  });
  f.mount();
  const list = within(screen.getByRole('region', { name: 'Goal 목록' }));
  await waitFor(() => {
    const goalRow = list.getByText('A g').closest('a')!;
    expect(within(goalRow).getByText('검토 멈춤')).toBeTruthy();
  });
  const goalRow = list.getByText('A g').closest('a')!;
  const draftRow = list.getByText('Dual draft').closest('a')!;
  const activeGoalRow = list.getByText('A h').closest('a')!;
  expect(list.getByRole('group', { name: '답이 필요함' }).textContent).toContain('2');
  expect(list.queryByText('G-1 · A g')).toBeNull();
  expect(within(goalRow).queryByText('0/2')).toBeNull();
  expect(within(goalRow).queryByText('등록 대기')).toBeNull();
  expect(within(draftRow).getByText('검토 멈춤')).toBeTruthy();
  expect(within(draftRow).queryByText('등록 대기')).toBeNull();
  expect(within(draftRow).queryByText('초안 수정')).toBeNull();
  expect(within(activeGoalRow).getByText('0/2')).toBeTruthy();
});

it('keeps untitled unlinked chats and standalone inbox obligations usable without detail prefetch', async () => {
  history.replaceState({}, '', '/?project=A'); const f = screenFixture();
  f.setChats([{ ...f.details.A.chat, goal: '', goal_seq: 0, title: '', has_draft: false }]);
  f.seed('A', { goals: [], tasks: [], inbox: [{ kind: 'engine_stopped', key: 'engine', title: 'Engine stopped', text: 'Start it from the header' }] });
  f.mount();
  const list = screen.getByRole('region', { name: 'Goal 목록' });
  expect(await within(list).findByRole('link', { name: /새 대화/ })).toBeTruthy();
  const engineRow = within(list).getByRole('link', { name: /Engine stopped.*엔진 정지/ });
  await userEvent.setup().click(engineRow);
  const notice = screen.getByRole('region', { name: '받은편지함' });
  expect(within(notice).getByText('Start it from the header')).toBeTruthy();
  expect(within(notice).getByRole('link', { name: '받은편지함' }).getAttribute('href')).toBe('/inbox');
  expect(f.calls.filter(call => call.path.startsWith('/api/design/'))).toHaveLength(0);
});

async function openGoalImport(user: ReturnType<typeof userEvent.setup>) {
  const nav = screen.getByRole('navigation', { name: '탐색' });
  expect(within(nav).queryByRole('button', { name: 'Goal 추가' })).toBeNull();
  await user.click(within(nav).getByRole('button', { name: '찾기' }));
  const palette = await screen.findByRole('dialog', { name: '찾기' });
  await user.type(within(palette).getByRole('combobox', { name: '찾기' }), 'Goal 추가');
  await user.click(await within(palette).findByRole('option', { name: /Goal 추가/ }));
  return screen.findByRole('dialog', { name: 'Goal 추가' });
}

it('validates manual Goal JSON locally, retains rejected input, and registers with the chosen source only after confirmation', async () => {
  const f = screenFixture(); f.mount(); const user = userEvent.setup();
  const dialog = await openGoalImport(user);
  const input = within(dialog).getByRole('textbox', { name: 'Goal JSON' }) as HTMLTextAreaElement;
  await user.type(input, 'invalid'); await user.click(within(dialog).getByRole('button', { name: '추가' }));
  expect(f.writes.calls).toHaveLength(0); expect(input.value).toBe('invalid');
  await user.clear(input); await user.paste('{"id":"new","tasks":[]}');
  await user.click(within(dialog).getByRole('button', { name: '추가' }));
  await waitFor(() => expect(f.writes.calls).toHaveLength(1));
  expect(f.writes.calls[0].path).toBe('/goal/add?project=A');
  expect(JSON.parse(String(f.writes.calls[0].init.body))).toEqual({ id: 'new', tasks: [] });
  await act(async () => f.writes.calls[0].reply({ error: 'Task required' }, 400));
  expect(input.value).toBe('{"id":"new","tasks":[]}');
  expect(within(dialog).getByRole('alert').textContent).toBe('Task required');
  await user.click(within(dialog).getByRole('button', { name: '취소' }));
  expect(f.writes.calls).toHaveLength(1);
});

it('requires an explicit project choice for Goal import in all-projects view, and opens Goal import immediately on direct foreign project entry', async () => {
  history.replaceState({}, '', '/');
  const f = screenFixture(); f.mount(); const user = userEvent.setup();
  let dialog = await openGoalImport(user);
  await user.click(within(dialog).getByRole('textbox', { name: 'Goal JSON' }));
  await user.paste('{"id":"all-scope","tasks":[]}');
  await user.click(within(dialog).getByRole('button', { name: '추가' }));
  expect(f.writes.calls).toHaveLength(0);
  expect(within(dialog).getByRole('alert').textContent).toBe('Goal을 등록할 프로젝트를 고르세요.');
  await user.click(within(dialog).getByRole('button', { name: /프로젝트/ }));
  await user.click(await screen.findByRole('option', { name: 'B' }));
  await user.click(within(dialog).getByRole('button', { name: '추가' }));
  await waitFor(() => expect(f.writes.calls).toHaveLength(1));
  expect(f.writes.calls[0].path).toBe('/goal/add?project=B');
  expect(JSON.parse(String(f.writes.calls[0].init.body))).toEqual({ id: 'all-scope', tasks: [] });
  await act(async () => f.writes.calls[0].reply({}));
  await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Goal 추가' })).toBeNull());

  // Switching to a direct foreign project filter opens Goal import immediately via Find and targets that project without waiting for project list.
  act(() => {
    history.pushState({}, '', '/?project=C');
    window.dispatchEvent(new Event('theora:navigate'));
  });
  dialog = await openGoalImport(user);
  await user.click(within(dialog).getByRole('textbox', { name: 'Goal JSON' }));
  await user.paste('{"id":"direct-c","tasks":[]}');
  await user.click(within(dialog).getByRole('button', { name: '추가' }));
  await waitFor(() => expect(f.writes.calls).toHaveLength(2));
  expect(f.writes.calls[1].path).toBe('/goal/add?project=C');
  await act(async () => f.writes.calls[1].reply({}));
});

it('keeps the draft register button disabled until a follow-up detail read finishes after an in-flight signal', async () => {
  const f = screenFixture();
  f.details.B.chat = { id: 8, project: 'B', title: 'Unlinked B', has_draft: true };
  f.details.B.drafts = [{ id: 'planned', title: 'Plan B', revision: 4, ready: true,
    body: { summary: 'Summary B', design: 'Full design B', tasks: [] } }];
  f.setChats([f.details.A.chat, f.details.B.chat]);
  const first = f.holdDetail(), second = f.holdDetail();
  f.mount();
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/design/8?project=B')).toHaveLength(1));
  act(() => f.store.tables({ project: 'B', tables: ['design_drafts'] }));
  const detailCalls = () => f.calls.filter(call => call.path === '/api/design/8?project=B');
  expect(detailCalls()).toHaveLength(1);
  expect(detailCalls()[0].init.signal?.aborted).toBe(false);
  await act(async () => first.resolve(Response.json(f.details.B)));
  expect(await screen.findByText('Summary B')).toBeTruthy();
  expect(detailCalls()).toHaveLength(2);
  const register = screen.getByRole('button', { name: '등록' });
  expect(register.hasAttribute('disabled')).toBe(true);
  await act(async () => second.resolve(Response.json(f.details.B)));
  await waitFor(() => expect(screen.getByRole('button', { name: '등록' }).hasAttribute('disabled')).toBe(false));
});

it('registers a ready revised draft from a Goal room reader using the same fresh gate and request as DraftPane', async () => {
  history.replaceState({}, '', '/goal/g?source=B&project=A');
  const f = screenFixture();
  f.details.B.drafts = [{
    id: 'D-1', title: 'Revised Goal B', revision: 4, goal_id: 'g', ready: true,
    body: { summary: 'Revised summary', design: 'Revised design B', tasks: [] },
  }];
  const first = f.holdDetail(), second = f.holdDetail();
  // The Goal room's draft reader opens from the page header bar.
  f.mount(<HeaderToolsProvider><HeaderBarSlot /><Shell><WorkspaceScreen /></Shell></HeaderToolsProvider>);
  const user = userEvent.setup();

  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/design/8?project=B')).toHaveLength(1));
  act(() => f.store.tables({ project: 'B', tables: ['design_drafts'] }));
  await act(async () => first.resolve(Response.json(f.details.B)));
  await waitFor(() => expect(f.calls.filter(call => call.path === '/api/design/8?project=B')).toHaveLength(2));

  // Open draft reader while follow-up detail read is still in flight: register is visible but disabled.
  await user.click(await screen.findByRole('button', { name: '초안 전체 보기' }));
  const dialog = screen.getByRole('dialog', { name: '초안 전체 보기' });
  const staleRegister = within(dialog).getByRole('button', { name: '등록' }) as HTMLButtonElement;
  expect(staleRegister.disabled).toBe(true);
  await user.click(staleRegister);
  expect(f.writes.calls).toHaveLength(0);

  // Once the latest detail read finishes, register becomes enabled and posts the same payload as DraftPane.
  await act(async () => second.resolve(Response.json(f.details.B)));
  await waitFor(() => expect((within(dialog).getByRole('button', { name: '등록' }) as HTMLButtonElement).disabled).toBe(false));

  await user.click(within(dialog).getByRole('button', { name: '등록' }));
  await waitFor(() => expect(f.writes.calls).toHaveLength(1));
  expect((within(dialog).getByRole('button', { name: '등록' }) as HTMLButtonElement).disabled).toBe(true);
  await user.click(within(dialog).getByRole('button', { name: '등록' }));
  expect(f.writes.calls).toHaveLength(1);
  expect(f.writes.calls[0].path).toBe('/design/register?project=B');
  expect(JSON.parse(String(f.writes.calls[0].init.body))).toEqual({ chat: 8, draft: 'D-1', revision: 4 });

  // Rejection shows inline alert and allows retry; success shows DraftPane's exact status + toast and stays disabled across reopen.
  await act(async () => f.writes.calls[0].reply({ error: '등록 준비가 된 판본이 아닙니다.' }, 409));
  expect(await within(dialog).findByRole('alert')).toHaveProperty('textContent', '등록 준비가 된 판본이 아닙니다.');
  expect((within(dialog).getByRole('button', { name: '등록' }) as HTMLButtonElement).disabled).toBe(false);

  await user.click(within(dialog).getByRole('button', { name: '등록' }));
  await waitFor(() => expect(f.writes.calls).toHaveLength(2));
  await act(async () => f.writes.calls[1].reply({ goal: 'g' }));
  const readerBody = (node: HTMLElement) => node.querySelector('.surface-dialog-body') as HTMLElement;
  expect(within(readerBody(dialog)).getByRole('status').textContent).toBe('Goal g를 등록했습니다.');
  expect(within(dialog).getByRole('region', { name: '알림' }).textContent).toContain('Goal g를 등록했습니다.');
  expect((within(dialog).getByRole('button', { name: '등록' }) as HTMLButtonElement).disabled).toBe(true);

  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '초안 전체 보기' })).toBeNull());
  await user.click(screen.getByRole('button', { name: '초안 전체 보기' }));
  const reopened = screen.getByRole('dialog', { name: '초안 전체 보기' });
  expect(within(readerBody(reopened)).getByRole('status').textContent).toBe('Goal g를 등록했습니다.');
  expect((within(reopened).getByRole('button', { name: '등록' }) as HTMLButtonElement).disabled).toBe(true);
});

it('renders /design?project=A as one chat pane without draft or tabs across widths, then stays one chat pane keeping unsent text and attachment after first send (no draft yet)', async () => {
  history.replaceState({}, '', '/design?project=A');
  const f = screenFixture();
  f.chatDetails['A/12'] = {
    chat: { id: 12, project: 'A', title: 'Started conversation' },
    drafts: [],
    turns: [{ id: 1 }],
  };
  f.mount();
  const user = userEvent.setup();

  for (const width of [1440, 900, 390]) {
    act(() => { window.innerWidth = width; window.dispatchEvent(new Event('resize')); });
    const chats = screen.getAllByRole('region', { name: 'Goal 대화' });
    expect(chats).toHaveLength(1);
    expect(chats[0].closest('.workspace-new-chat')).toBeTruthy();
    expect(document.querySelector('.workspace-panes')).toBeNull();
    expect(screen.queryByRole('region', { name: '초안' })).toBeNull();
    expect(screen.queryByRole('tablist')).toBeNull();
    expect(screen.queryByRole('tab', { name: '진행' })).toBeNull();
    expect(screen.queryByRole('tab', { name: '대화' })).toBeNull();
  }

  act(() => { window.innerWidth = 1440; window.dispatchEvent(new Event('resize')); });
  const initialInput = await waitFor(() => {
    const box = screen.getByRole('textbox', { name: '메시지 (32 KiB)' }) as HTMLTextAreaElement;
    expect(box.disabled).toBe(false);
    return box;
  });
  await user.type(initialInput, '첫 메시지');
  await user.click(screen.getByRole('button', { name: '보내기 (Ctrl+Enter)' }));
  await waitFor(() => expect(f.writes.calls).toHaveLength(1));
  expect(f.writes.calls[0].path).toBe('/design/send?project=A');
  expect(JSON.parse(String(f.writes.calls[0].init.body))).toMatchObject({ text: '첫 메시지', accepts_choices: true });

  // Continue composing text and attach a file while the first send is in flight.
  await user.type(initialInput, '이어 쓰던 글');
  const fileInput = screen.getByRole('region', { name: 'Goal 대화' }).querySelector<HTMLInputElement>('input[type=file]')!;
  await user.upload(fileInput, new File(['draft bytes'], 'note.txt', { type: 'text/plain' }));
  await screen.findByRole('button', { name: 'note.txt 제거' });

  await act(async () => { f.writes.calls[0].reply({ chat: 12, turn: 1 }); });
  await waitFor(() => expect(location.pathname).toBe('/design/12'));

  // No draft yet: the started chat stays the only pane; the draft side panel waits for a saved draft.
  const visibleChat = await waitFor(() => {
    const chat = screen.getByRole('region', { name: 'Goal 대화' });
    expect(chat.closest('.workspace-panes[data-solo]')).toBeTruthy();
    return chat;
  });
  expect(screen.queryByRole('region', { name: '초안' })).toBeNull();
  expect(screen.queryByRole('tablist')).toBeNull();
  const nextInput = within(visibleChat).getByRole('textbox', { name: '메시지 (32 KiB)' }) as HTMLTextAreaElement;
  await waitFor(() => expect(nextInput.value).toBe('이어 쓰던 글'));
  expect(within(visibleChat).getByRole('button', { name: 'note.txt 제거' })).toBeTruthy();
});
