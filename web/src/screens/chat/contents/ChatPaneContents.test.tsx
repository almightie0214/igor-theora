import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import type { ReactNode } from 'react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../../../app/language';
import { HeaderBarSlot, HeaderToolsProvider } from '../../../header/HeaderTools';
import { deferred } from '../../chat-files/test-helpers';
import { DraftPane } from '../../workspace/DraftPane';
import type { DesignDetail } from '../../workspace/details';
import { readFixture, ready } from '../../workspace/test-harness';
import { ChatPane } from '../ChatPane';
import type { ChatRead } from '../types';
import type { ContentsChat, ContentsDraft } from './types';

/** ChatPane puts its draft reader and chat menu in the page header bar. */
function withBar(f: ReturnType<typeof readFixture>) {
  return { wrapper: ({ children }: { children: ReactNode }) => <f.Wrapper><HeaderToolsProvider>
    <header><HeaderBarSlot /></header>{children}
  </HeaderToolsProvider></f.Wrapper> };
}

/** Astryx menu rows act on a release under the pointer, which happy-dom cannot place; a row's click is what a release ends in. */
const choose = (row: HTMLElement) => act(() => { fireEvent.click(row); });
beforeEach(() => {
  history.replaceState({}, '', '/design/7?project=A&source=B');
  window.innerWidth = 1200;
  applyLanguage({
    langCode: 'ko',
    languages: [],
    t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])),
  });
});

afterEach(() => {
  applyLanguage({ langCode: 'ko', languages: [], t: id => id });
});

it('wires ChatHeading into ChatPane while preserving compose draft, open scope dialog, and Goal draft reader across SSE updates', async () => {
  const user = userEvent.setup();
  const calls: { path: string; body: unknown }[] = [];
  let failScope = true;
  const f = readFixture(async (path, init) => {
    if (init.method !== 'POST') return Response.json({});
    calls.push({ path: String(path), body: init.body ? JSON.parse(String(init.body)) : null });
    if (failScope) {
      failScope = false;
      return Response.json({ error: 'invalid folder' }, { status: 400 });
    }
    return Response.json({ chat: 7 });
  });

  const activeDraft: ContentsDraft = {
    id: 'goal-draft',
    title: '후속 초안',
    revision: 2,
    ready: true,
    body: {
      summary: '후속 요약',
      design: '후속 설계 본문',
      tasks: [{ id: 't1', title: '첫 작업', deps: [], touches: ['web/'], spec: '작업 명세' }],
    },
  };
  const registeredDraft: ContentsDraft = {
    id: 'done-draft',
    title: '등록 초안',
    revision: 1,
    ready: false,
    goal_id: 'g-1',
  };
  const chat: ContentsChat = {
    id: 7, project: 'B', title: '연결 대화', goal: 'g-1', mode: 'sandbox', folders: ['/repo'],
    uncached: 600, cached: 400, output: 100,
  };
  const makeDetail = (nextChat: ContentsChat) => ({
    chat: nextChat,
    drafts: [registeredDraft, activeDraft],
    turns: [{ id: 10, text: '질문 원문', answer: '답변 원문', delivery: 'done', created_at: '2026-10-17T01:00:00Z', answered_at: '2026-10-17T01:01:00Z' }],
  });

  const renderPane = (nextChat: ContentsChat) => (
    <ChatPane target={{ kind: 'goal', goal: 'g-1', project: 'B' }} chat={nextChat}
      detail={ready(makeDetail(nextChat)) as unknown as ChatRead} active attention={false} />
  );

  const view = render(renderPane(chat), withBar(f));
  // The pane has no heading of its own: no usage line or Goal link outside the header bar menu.
  expect(screen.queryByText(/누적 사용량/)).toBeNull();
  expect(screen.queryByRole('link', { name: 'Goal g-1 확인' })).toBeNull();

  // Goal-linked chat with an active draft opens the shared DraftReader modal.
  await user.click(screen.getByRole('button', { name: '초안 전체 보기' }));
  const draftDialog = screen.getByRole('dialog', { name: '초안 전체 보기' });
  expect(draftDialog.textContent).toContain('후속 설계 본문');
  await user.click(within(draftDialog).getByRole('tab', { name: 'Task' }));
  expect(within(draftDialog).getByRole('grid', { name: '설계 초안 Task' }).textContent).toContain('첫 작업');
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '초안 전체 보기' })).toBeNull());

  // Compose input and scope dialog survive an SSE update; failed scope retries with a single POST each time.
  const compose = screen.getByRole('textbox', { name: '메시지 (32 KiB)' }) as HTMLTextAreaElement;
  await waitFor(() => expect(compose.disabled).toBe(false));
  await user.type(compose, '작성 중');
  compose.setSelectionRange(1, 3);
  fireEvent.select(compose);
  const trigger = screen.getByRole('button', { name: '대화 메뉴' });
  await user.click(trigger);
  await choose(screen.getByRole('menuitem', { name: '설정' }));
  const scopeDialog = screen.getByRole('dialog', { name: '대화 설정' });
  const folders = within(scopeDialog).getByRole('textbox', { name: '작업 폴더 (한 줄에 하나)' }) as HTMLTextAreaElement;
  await user.clear(folders);
  await user.type(folders, '/next');
  await user.click(within(scopeDialog).getByRole('button', { name: '저장' }));
  expect(await within(scopeDialog).findByRole('alert')).toHaveProperty('textContent', 'invalid folder');

  // SSE update arrives while dialog is open.
  act(() => f.store.rows({ source: 'B', inbox: [] }));
  view.rerender(renderPane({ ...chat, title: 'SSE 갱신 제목' }));
  expect(screen.getByRole('dialog', { name: '대화 설정' })).toBe(scopeDialog);
  expect(folders.value).toBe('/next');
  expect([compose.value, compose.selectionStart, compose.selectionEnd]).toEqual(['작성 중', 1, 3]);

  await user.click(within(scopeDialog).getByRole('button', { name: '저장' }));
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '대화 설정' })).toBeNull());
  expect(calls).toHaveLength(2);
  expect(calls[1]).toEqual({ path: '/design/scope?project=B', body: { chat: 7, mode: 'sandbox', folders: ['/next'] } });
  expect(document.activeElement).toBe(trigger);
});

it('wires DraftReader and active draft filtering into DraftPane with single-POST register, toast, and SSE continuity', async () => {
  const user = userEvent.setup();
  const calls: { path: string; body: unknown }[] = [];
  let failRegister = true;
  const f = readFixture(async (path, init) => {
    calls.push({ path: String(path), body: init.body ? JSON.parse(String(init.body)) : null });
    if (failRegister) {
      failRegister = false;
      return Response.json({ error: '등록 준비가 된 판본이 아닙니다.' }, { status: 409 });
    }
    return Response.json({ goal: 'two' });
  });

  const detail = {
    chat: { id: 8, project: 'B', title: '초안 방' },
    turns: [],
    drafts: [
      { id: 'done', title: '끝난 초안', revision: 1, ready: false, goal_id: 'g-done', body: { summary: '숨겨야 함', design: '숨김' } },
      {
        id: 'D-2',
        title: '등록 대상',
        revision: 3,
        ready: true,
        body: {
          summary: '등록 요약',
          design: '등록 설계 원문',
          tasks: [
            { id: 't2', title: '둘째', deps: ['t1'], touches: ['b.ts'], spec: '둘째 스펙' },
            { id: 't1', title: '첫째', deps: [], touches: ['a.ts'], spec: '첫째 스펙' },
          ],
        },
      },
    ],
  } as unknown as DesignDetail;

  const renderDraft = (next: DesignDetail) => (
    <>
      <DraftPane target={{ kind: 'chat', chat: 8, project: 'B' }} detail={ready(next)} />
    </>
  );

  const view = render(renderDraft(detail), { wrapper: f.Wrapper });
  expect(screen.getByText('등록 요약')).toBeTruthy();
  expect(screen.queryByText('숨겨야 함')).toBeNull();

  // Open full draft dialog, switch to Task tab, survive SSE rerender without losing tab or dialog.
  await user.click(screen.getByRole('button', { name: '초안 전체 보기' }));
  const dialog = screen.getByRole('dialog', { name: '초안 전체 보기' });
  await user.click(within(dialog).getByRole('tab', { name: 'Task' }));
  const grid = within(dialog).getByRole('grid', { name: '설계 초안 Task' });
  await user.click(within(grid).getByRole('button', { name: 'id' }));
  expect(within(grid).getAllByRole('row')[1].textContent).toContain('t1');

  view.rerender(renderDraft({ ...detail, chat: { ...detail.chat, title: 'SSE 갱신 방' } }));
  expect(screen.getByRole('dialog', { name: '초안 전체 보기' })).toBe(dialog);
  expect(within(dialog).getByRole('tab', { name: 'Task' }).getAttribute('aria-selected')).toBe('true');

  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '초안 전체 보기' })).toBeNull());

  // Copy JSON button works from DraftPane summary.
  await user.click(screen.getByRole('button', { name: '초안 JSON 복사' }));
  expect(JSON.parse(await navigator.clipboard.readText())).toMatchObject({ summary: '등록 요약' });
  expect(screen.getByRole('region', { name: '알림' }).textContent).toContain('복사됨');

  // Register sends 1 POST on 409 error and 1 POST on retry, then shows toast + status without extra GETs.
  const register = screen.getByRole('button', { name: '등록' }) as HTMLButtonElement;
  await user.click(register);
  expect(await screen.findByRole('alert')).toHaveProperty('textContent', '등록 준비가 된 판본이 아닙니다.');
  expect(register.disabled).toBe(false);

  await user.click(register);
  await waitFor(() => expect(calls).toHaveLength(2));
  expect(calls[1]).toEqual({ path: '/design/register?project=B', body: { chat: 8, draft: 'D-2', revision: 3 } });
  expect(screen.getByRole('region', { name: '알림' }).textContent).toContain('Goal two를 등록했습니다.');
  expect(register.disabled).toBe(true);
});

const sharedMemoryDrafts: ContentsDraft[] = [
  {
    id: 'first',
    title: '첫 초안',
    revision: 1,
    ready: false,
    body: {
      summary: '첫 요약',
      design: '첫 설계',
      tasks: [{ id: 't1', title: '작업 1', deps: [], touches: ['a.ts'], spec: '첫 작업 명세' }],
    },
  },
  {
    id: 'second',
    title: '둘째 초안',
    revision: 2,
    ready: true,
    body: {
      summary: '둘째 요약',
      design: '둘째 설계',
      tasks: [{ id: 't2', title: '작업 2', deps: ['t1'], touches: ['b.ts'], spec: '둘째 작업 명세' }],
    },
  },
];

it('preserves draft selection, tab, task spec disclosure, and scroll across modal close/reopen in ChatPane', async () => {
  const user = userEvent.setup();
  const f = readFixture();
  const chatSeven: ContentsChat = { id: 7, project: 'B', title: 'Goal 대화', goal: 'g-1' };
  const chatNine: ContentsChat = { id: 9, project: 'B', title: '다른 대화', goal: 'g-2' };
  const renderChatPane = (chat: ContentsChat) => (
    <>
      <ChatPane target={{ kind: 'goal', goal: chat.goal ?? 'g-1', project: chat.project }} chat={chat}
        detail={ready({ chat, drafts: sharedMemoryDrafts, turns: [] }) as unknown as ChatRead} active attention={false} />
    </>
  );

  const chatView = render(renderChatPane(chatSeven), withBar(f));
  await user.click(screen.getByRole('button', { name: '초안 전체 보기' }));
  let dialog = screen.getByRole('dialog', { name: '초안 전체 보기' });
  await user.click(within(dialog).getByRole('button', { name: 'second · 둘째 초안' }));
  await user.click(within(dialog).getByRole('tab', { name: 'Task' }));
  const chatSpecSummary = within(dialog).getByText('t2 · 작업 2');
  await user.click(chatSpecSummary);
  expect((chatSpecSummary.closest('details') as HTMLDetailsElement).open).toBe(true);
  (dialog.querySelector('.surface-dialog-body') as HTMLElement).scrollTop = 148;
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '초안 전체 보기' })).toBeNull());

  // Reopen in the same chat: selection, tab, disclosure, and scroll remain intact.
  await user.click(screen.getByRole('button', { name: '초안 전체 보기' }));
  dialog = screen.getByRole('dialog', { name: '초안 전체 보기' });
  expect(within(dialog).getByRole('button', { name: 'second · 둘째 초안' }).getAttribute('aria-pressed')).toBe('true');
  expect(within(dialog).getByRole('tab', { name: 'Task' }).getAttribute('aria-selected')).toBe('true');
  expect((within(dialog).getByText('t2 · 작업 2').closest('details') as HTMLDetailsElement).open).toBe(true);
  expect((dialog.querySelector('.surface-dialog-body') as HTMLElement).scrollTop).toBe(148);
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '초안 전체 보기' })).toBeNull());

  // Switching to another chat starts fresh, and returning restores chat 7's reading state.
  chatView.rerender(renderChatPane(chatNine));
  await user.click(screen.getByRole('button', { name: '초안 전체 보기' }));
  dialog = screen.getByRole('dialog', { name: '초안 전체 보기' });
  expect(within(dialog).getByRole('button', { name: 'first · 첫 초안' }).getAttribute('aria-pressed')).toBe('true');
  expect(within(dialog).getByRole('tab', { name: '설계' }).getAttribute('aria-selected')).toBe('true');
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '초안 전체 보기' })).toBeNull());

  chatView.rerender(renderChatPane(chatSeven));
  await user.click(screen.getByRole('button', { name: '초안 전체 보기' }));
  dialog = screen.getByRole('dialog', { name: '초안 전체 보기' });
  expect(within(dialog).getByRole('button', { name: 'second · 둘째 초안' }).getAttribute('aria-pressed')).toBe('true');
  expect(within(dialog).getByRole('tab', { name: 'Task' }).getAttribute('aria-selected')).toBe('true');
  expect((dialog.querySelector('.surface-dialog-body') as HTMLElement).scrollTop).toBe(148);
});

it('preserves draft selection, tab, task spec disclosure, and scroll across modal close/reopen in DraftPane', async () => {
  const user = userEvent.setup();
  const f = readFixture();
  const makeDraftDetail = (id: number) => ({
    chat: { id, project: 'B', title: `초안 방 ${id}` },
    turns: [],
    drafts: sharedMemoryDrafts,
  }) as unknown as DesignDetail;
  const renderDraftPane = (id: number) => (
    <>
      <DraftPane target={{ kind: 'chat', chat: id, project: 'B' }} detail={ready(makeDraftDetail(id))} />
    </>
  );

  const draftView = render(renderDraftPane(8), { wrapper: f.Wrapper });
  await user.click(screen.getByRole('button', { name: '초안 전체 보기' }));
  let dialog = screen.getByRole('dialog', { name: '초안 전체 보기' });
  await user.click(within(dialog).getByRole('button', { name: 'second · 둘째 초안' }));
  await user.click(within(dialog).getByRole('tab', { name: 'Task' }));
  const draftSpecSummary = within(dialog).getByText('t2 · 작업 2');
  await user.click(draftSpecSummary);
  expect((draftSpecSummary.closest('details') as HTMLDetailsElement).open).toBe(true);
  (dialog.querySelector('.surface-dialog-body') as HTMLElement).scrollTop = 112;
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '초안 전체 보기' })).toBeNull());

  // DraftPane keeps selection synced and reopening restores tab, spec disclosure, and scroll.
  expect(screen.getByText('둘째 요약')).toBeTruthy();
  await user.click(screen.getByRole('button', { name: '초안 전체 보기' }));
  dialog = screen.getByRole('dialog', { name: '초안 전체 보기' });
  expect(within(dialog).getByRole('button', { name: 'second · 둘째 초안' }).getAttribute('aria-pressed')).toBe('true');
  expect(within(dialog).getByRole('tab', { name: 'Task' }).getAttribute('aria-selected')).toBe('true');
  expect((within(dialog).getByText('t2 · 작업 2').closest('details') as HTMLDetailsElement).open).toBe(true);
  expect((dialog.querySelector('.surface-dialog-body') as HTMLElement).scrollTop).toBe(112);
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '초안 전체 보기' })).toBeNull());

  // Visiting chat 10 in DraftPane isolates state; returning to chat 8 restores it.
  draftView.rerender(renderDraftPane(10));
  expect(screen.getByText('첫 요약')).toBeTruthy();
  draftView.rerender(renderDraftPane(8));
  expect(screen.getByText('둘째 요약')).toBeTruthy();
  await user.click(screen.getByRole('button', { name: '초안 전체 보기' }));
  dialog = screen.getByRole('dialog', { name: '초안 전체 보기' });
  expect(within(dialog).getByRole('tab', { name: 'Task' }).getAttribute('aria-selected')).toBe('true');
  expect((within(dialog).getByText('t2 · 작업 2').closest('details') as HTMLDetailsElement).open).toBe(true);
  expect((dialog.querySelector('.surface-dialog-body') as HTMLElement).scrollTop).toBe(112);
});

it('shows register only for ready drafts in a Goal room reader, gates on fresh, and preserves in-flight/isolated state across close and draft switches', async () => {
  const user = userEvent.setup();
  const calls: { path: string; body: unknown }[] = [];
  const pending = deferred<Response>();
  const f = readFixture(async (path, init) => {
    if (init.method !== 'POST') return Response.json({});
    const body = init.body ? JSON.parse(String(init.body)) : null;
    calls.push({ path: String(path), body });
    if (body?.draft === 'D-1') return pending.promise;
    return Response.json({ goal: 'g-next' });
  });

  const chat: ContentsChat = { id: 7, project: 'B', title: 'Goal 대화', goal: 'g-1' };
  const notReadyDraft: ContentsDraft = {
    id: 'D-3', title: '미검토 초안', revision: 1, ready: false,
    body: { design: '아직 검토 전' },
  };
  const revisedGoalDraft: ContentsDraft = {
    id: 'D-1', title: '고친 Goal 초안', revision: 2, goal_id: 'g-1', ready: true,
    body: { design: '고친 설계' },
  };
  const secondReadyDraft: ContentsDraft = {
    id: 'D-2', title: '후속 ready 초안', revision: 1, ready: true,
    body: { design: '후속 설계' },
  };
  const renderRoom = (fresh: boolean, drafts: readonly ContentsDraft[]) => (
    <ChatPane target={{ kind: 'goal', goal: 'g-1', project: 'B' }} chat={chat}
      detail={{ ...ready({ chat, drafts, turns: [] }), phase: fresh ? 'ready' : 'refreshing', fresh } as unknown as ChatRead}
      active attention={false} />
  );

  // Registered draft that is not ready is filtered out, leaving no draft reader trigger.
  const view = render(renderRoom(true, [{ ...revisedGoalDraft, ready: false }]), withBar(f));
  expect(screen.queryByRole('button', { name: '초안 전체 보기' })).toBeNull();

  // Unreviewed draft shows reader with no register button; switching to ready revised draft shows register button.
  view.rerender(renderRoom(false, [notReadyDraft, revisedGoalDraft, secondReadyDraft]));
  await user.click(screen.getByRole('button', { name: '초안 전체 보기' }));
  let dialog = screen.getByRole('dialog', { name: '초안 전체 보기' });
  expect(within(dialog).queryByRole('button', { name: '등록' })).toBeNull();

  await user.click(within(dialog).getByRole('button', { name: 'D-1 · 고친 Goal 초안' }));
  expect((within(dialog).getByRole('button', { name: '등록' }) as HTMLButtonElement).disabled).toBe(true);

  // Fresh detail enables register; closing and reopening while in flight keeps it busy and blocks duplicate POSTs.
  view.rerender(renderRoom(true, [notReadyDraft, revisedGoalDraft, secondReadyDraft]));
  const registerButton = within(dialog).getByRole('button', { name: '등록' }) as HTMLButtonElement;
  expect(registerButton.disabled).toBe(false);
  await user.click(registerButton);
  await waitFor(() => expect(calls).toHaveLength(1));
  expect(calls[0]).toEqual({ path: '/design/register?project=B', body: { chat: 7, draft: 'D-1', revision: 2 } });

  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '초안 전체 보기' })).toBeNull());
  await user.click(screen.getByRole('button', { name: '초안 전체 보기' }));
  dialog = screen.getByRole('dialog', { name: '초안 전체 보기' });
  expect((within(dialog).getByRole('button', { name: '등록' }) as HTMLButtonElement).disabled).toBe(true);
  await user.click(within(dialog).getByRole('button', { name: '등록' }));
  expect(calls).toHaveLength(1);

  // Switching to another ready draft while D-1 is in flight remains enabled and isolated.
  const readerBody = (node: HTMLElement) => node.querySelector('.surface-dialog-body') as HTMLElement;
  await user.click(within(dialog).getByRole('button', { name: 'D-2 · 후속 ready 초안' }));
  expect((within(dialog).getByRole('button', { name: '등록' }) as HTMLButtonElement).disabled).toBe(false);
  await user.click(within(dialog).getByRole('button', { name: '등록' }));
  await waitFor(() => expect(calls).toHaveLength(2));
  expect(calls[1]).toEqual({ path: '/design/register?project=B', body: { chat: 7, draft: 'D-2', revision: 1 } });
  expect(within(readerBody(dialog)).getByRole('status').textContent).toBe('Goal g-next를 등록했습니다.');

  // Resolving D-1 while viewing D-2 updates D-1's own status without overwriting D-2.
  await act(async () => { pending.resolve(Response.json({ goal: 'g-1' })); });
  await waitFor(() => expect(within(dialog).getByRole('region', { name: '알림' }).textContent).toContain('Goal g-1를 등록했습니다.'));
  expect(within(readerBody(dialog)).getByRole('status').textContent).toBe('Goal g-next를 등록했습니다.');

  await user.click(within(dialog).getByRole('button', { name: 'D-1 · 고친 Goal 초안' }));
  expect(within(readerBody(dialog)).getByRole('status').textContent).toBe('Goal g-1를 등록했습니다.');
  expect((within(dialog).getByRole('button', { name: '등록' }) as HTMLButtonElement).disabled).toBe(true);

  // Switching back to the not-ready draft hides the register button and status.
  await user.click(within(dialog).getByRole('button', { name: 'D-3 · 미검토 초안' }));
  expect(within(dialog).queryByRole('button', { name: '등록' })).toBeNull();
  expect(within(readerBody(dialog)).queryByRole('status')).toBeNull();
});
