import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { applyLanguage } from '../../../app/language';
import { deferred } from '../../chat-files/test-helpers';
import { readFixture } from '../../workspace/test-harness';
import { ConsoleDataProvider } from '../../../data';
import { Header } from '../../../header/Header';
import { HeaderServices } from '../../../header/HeaderServices';
import { Shell } from '../../../shell/Shell';
import { ChatHeading } from './ChatHeading';
import type { ContentsChat, ContentsDraft } from './types';

function setWidth(width: number) {
  window.innerWidth = width;
  act(() => { window.dispatchEvent(new Event('resize')); });
}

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

it('shows inline cumulative usage and registered Goal links on wide screens, folds usage on medium, and moves reading into menu on phone', async () => {
  const user = userEvent.setup();
  const f = readFixture();
  const chat: ContentsChat = {
    id: 7, project: 'B', title: '긴 설계 대화 제목', uncached: 1000, cached: 500, output: 250,
  };
  const drafts: ContentsDraft[] = [
    { id: 'one', title: '등록됨', revision: 2, ready: false, goal_id: 'g-one' },
    { id: 'two', title: '진행 중', revision: 1, ready: false },
  ];

  render(
    <>
      <ChatHeading chat={chat} drafts={drafts} project="B" attention={false} active />
    </>,
    { wrapper: f.Wrapper },
  );

  // Wide (>= 1000px): inline usage and Goal link are visible outside the menu.
  expect(screen.getByText('누적 사용량 · 입력 1.5k (캐시 500) · 출력 250')).toBeTruthy();
  const wideLink = screen.getByRole('link', { name: 'Goal g-one 확인' });
  expect(wideLink.getAttribute('href')).toBe('/goal/g-one?project=A&source=B');

  // Medium (689..999px): cumulative usage is a foldable toggle and sends no requests.
  setWidth(800);
  const foldButton = screen.getByRole('button', { name: /사용량 · 입력 1\.5k/ });
  expect(foldButton.getAttribute('aria-expanded')).toBe('false');
  expect(screen.queryByText('누적 사용량 · 입력 1.5k (캐시 500) · 출력 250')).toBeNull();
  await user.click(foldButton);
  expect(foldButton.getAttribute('aria-expanded')).toBe('true');
  expect(screen.getByText('누적 사용량 · 입력 1.5k (캐시 500) · 출력 250')).toBeTruthy();
  expect(f.requests.calls).toHaveLength(0);

  // Phone (< 689px): inline meta leaves the header and appears inside the chat menu reading block.
  setWidth(390);
  expect(screen.queryByText('누적 사용량 · 입력 1.5k (캐시 500) · 출력 250')).toBeNull();
  expect(screen.queryByRole('link', { name: 'Goal g-one 확인' })).toBeNull();
  await user.click(screen.getByRole('button', { name: '대화 메뉴' }));
  expect(screen.getByText('누적 사용량 · 입력 1.5k (캐시 500) · 출력 250')).toBeTruthy();
  const phoneGoalItem = screen.getByRole('menuitem', { name: 'Goal g-one 확인' });
  expect(phoneGoalItem.tagName).toBe('A');
  expect(phoneGoalItem.getAttribute('href')).toBe('/goal/g-one?project=A&source=B');
  expect(screen.getAllByRole('menuitem').map(node => node.textContent)).toEqual([
    'Goal g-one 확인', '설정', '압축', '초기화', '삭제',
  ]);
});

it('focuses registered Goal link first in phone menu, supports keyboard traversal, activation, Escape restore, and falls back to scope without Goals', async () => {
  const user = userEvent.setup();
  const f = readFixture();
  window.innerWidth = 390;
  const chat: ContentsChat = {
    id: 7, project: 'B', title: '등록 대화', uncached: 400, cached: 100, output: 50,
  };
  const withGoals: ContentsDraft[] = [
    { id: 'one', title: '첫 등록', revision: 1, ready: false, goal_id: 'g-one' },
    { id: 'two', title: '둘째 등록', revision: 1, ready: false, goal_id: 'g-two' },
  ];
  const ui = (drafts: readonly ContentsDraft[]) => (
    <>
      <ChatHeading chat={chat} drafts={drafts} project="B" attention={false} active />
    </>
  );

  const view = render(ui(withGoals), { wrapper: f.Wrapper });
  const trigger = screen.getByRole('button', { name: '대화 메뉴' });

  // Enter opens with first focus strategy on the first registered Goal link (not scope).
  // happy-dom leaves initial overlay focus on the popover container; Tab enters the menu's roving tabIndex=0 item.
  trigger.focus();
  await user.keyboard('{Enter}');
  const firstGoal = screen.getByRole('menuitem', { name: 'Goal g-one 확인' });
  const secondGoal = screen.getByRole('menuitem', { name: 'Goal g-two 확인' });
  const scopeItem = screen.getByRole('menuitem', { name: '설정' });
  expect(firstGoal.tabIndex).toBe(0);
  expect(scopeItem.tabIndex).toBe(-1);
  await user.tab();
  expect(document.activeElement).toBe(firstGoal);

  // Arrow keys move across Goal links into actions, skipping reading block and separator.
  await user.keyboard('{ArrowDown}');
  expect(document.activeElement).toBe(secondGoal);
  await user.keyboard('{ArrowDown}');
  expect(document.activeElement).toBe(scopeItem);
  await user.keyboard('{ArrowUp}');
  expect(document.activeElement).toBe(secondGoal);
  await user.keyboard('{ArrowUp}');
  expect(document.activeElement).toBe(firstGoal);

  // Escape closes the phone menu and returns focus to the trigger.
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('menu', { name: '대화 메뉴' })).toBeNull());
  expect(document.activeElement).toBe(trigger);

  // ArrowDown opens on the first Goal link and Enter activates navigation to that Goal.
  await user.keyboard('{ArrowDown}');
  const reopenedGoal = screen.getByRole('menuitem', { name: 'Goal g-one 확인' });
  expect(reopenedGoal.tabIndex).toBe(0);
  await user.tab();
  expect(document.activeElement).toBe(reopenedGoal);
  await user.keyboard('{Enter}');
  await waitFor(() => expect(screen.queryByRole('menu', { name: '대화 메뉴' })).toBeNull());
  expect(location.pathname).toBe('/goal/g-one');
  expect(new URLSearchParams(location.search).get('project')).toBe('A');
  expect(new URLSearchParams(location.search).get('source')).toBe('B');

  // Without registered Goals, first focus in the phone menu lands on scope.
  view.rerender(ui([]));
  trigger.focus();
  await user.keyboard('{Enter}');
  const fallbackScope = screen.getByRole('menuitem', { name: '설정' });
  expect(fallbackScope.tabIndex).toBe(0);
  await user.tab();
  expect(document.activeElement).toBe(fallbackScope);
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('menu', { name: '대화 메뉴' })).toBeNull());
  expect(document.activeElement).toBe(trigger);
});

it('handles scope errors across SSE rerenders, prevents duplicate submission while busy, and restores focus to the trigger', async () => {
  const user = userEvent.setup();
  const calls: { path: string; body: unknown }[] = [];
  const pending = deferred<Response>();
  let attempt = 0;
  const f = readFixture(async (path, init) => {
    calls.push({ path: String(path), body: init.body ? JSON.parse(String(init.body)) : null });
    attempt++;
    if (attempt === 1) return Response.json({ error: 'invalid folder' }, { status: 400 });
    return pending.promise;
  });

  const baseChat: ContentsChat = {
    id: 7, project: 'B', title: '한 대화', mode: 'sandbox', folders: ['/old'],
  };
  const ui = (chat: ContentsChat) => (
    <>
      <ChatHeading chat={chat} drafts={[]} project="B" attention={false} active />
    </>
  );

  const view = render(ui(baseChat), { wrapper: f.Wrapper });
  const trigger = screen.getByRole('button', { name: '대화 메뉴' });
  await user.click(trigger);
  await user.click(screen.getByRole('menuitem', { name: '설정' }));

  const dialog = screen.getByRole('dialog', { name: '대화 설정' });
  const modeTrigger = within(dialog).getByRole('button', { name: /모드/ });
  await user.click(modeTrigger);
  await user.click(screen.getByRole('option', { name: '자유 모드' }));

  const folders = within(dialog).getByRole('textbox', { name: '작업 폴더 (한 줄에 하나)' }) as HTMLTextAreaElement;
  await user.clear(folders);
  await user.type(folders, '/first{enter}/second');
  folders.setSelectionRange(1, 5);

  // First submission fails with 400 and preserves input, selection, and error across SSE title update.
  const save = within(dialog).getByRole('button', { name: '저장' });
  await user.click(save);
  expect(await within(dialog).findByRole('alert')).toHaveProperty('textContent', 'invalid folder');
  view.rerender(ui({ ...baseChat, title: '갱신된 대화', mode: 'sandbox', folders: ['/reset-by-sse'] }));
  expect(screen.getByRole('dialog', { name: '대화 설정' })).toBe(dialog);
  expect(folders.value).toBe('/first\n/second');
  expect(within(dialog).getByRole('alert').textContent).toBe('invalid folder');

  // Second submission locks confirm & Escape while in flight and surfaces warnings on 200.
  await user.click(save);
  await waitFor(() => expect(calls).toHaveLength(2));
  expect(calls[1]).toEqual({
    path: '/design/scope?project=B',
    body: { chat: 7, mode: 'unrestricted', folders: ['/first', '/second'] },
  });
  expect((within(dialog).getByRole('button', { name: '취소' }) as HTMLButtonElement).disabled).toBe(true);
  await user.keyboard('{Escape}');
  expect(screen.getByRole('dialog', { name: '대화 설정' })).toBeTruthy();

  await act(async () => {
    pending.resolve(Response.json({
      chat: 7,
      warnings: [{ folder: '/first', operation: 'label', error: 'access denied' }],
    }));
  });
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(document.activeElement).toBe(trigger);
  expect(calls).toHaveLength(2);
  expect(screen.getByRole('region', { name: '알림' }).textContent).toContain('/first (label): access denied');
});

it('runs compact directly, confirms reset and delete with navigation, and blocks delete when running or guarded by delete_reason', async () => {
  const user = userEvent.setup();
  const calls: { path: string; body: unknown }[] = [];
  let failDelete = true;
  const f = readFixture(async (path, init) => {
    const url = String(path);
    calls.push({ path: url, body: init.body ? JSON.parse(String(init.body)) : null });
    if (url.startsWith('/design/delete') && failDelete) {
      failDelete = false;
      return Response.json({ error: '작업 중에는 삭제할 수 없습니다. 먼저 중지하세요.' }, { status: 409 });
    }
    return Response.json({ chat: 7 });
  });

  const baseChat: ContentsChat = { id: 7, project: 'B', title: '작업 대화', running: false };
  const ui = (chat: ContentsChat, active = true) => (
    <>
      <ChatHeading chat={chat} drafts={[]} project="B" attention={false} active={active} />
    </>
  );

  const view = render(ui(baseChat), { wrapper: f.Wrapper });
  const trigger = screen.getByRole('button', { name: '대화 메뉴' });

  // Compact runs immediately without a dialog and sends a single POST.
  await user.click(trigger);
  await user.click(screen.getByRole('menuitem', { name: '압축' }));
  await waitFor(() => expect(calls).toEqual([{ path: '/design/compact?project=B', body: { chat: 7 } }]));
  expect(screen.queryByRole('dialog')).toBeNull();

  // Reset opens dialog; cancel does not POST; confirm posts /design/reset.
  await user.click(trigger);
  await user.click(screen.getByRole('menuitem', { name: '초기화' }));
  await user.click(screen.getByRole('button', { name: '취소' }));
  expect(calls).toHaveLength(1);
  expect(document.activeElement).toBe(trigger);

  await user.click(trigger);
  await user.click(screen.getByRole('menuitem', { name: '초기화' }));
  await user.click(within(screen.getByRole('dialog', { name: '대화 초기화' })).getByRole('button', { name: '초기화' }));
  await waitFor(() => expect(calls).toHaveLength(2));
  expect(calls[1]).toEqual({ path: '/design/reset?project=B', body: { chat: 7 } });

  // Live running state disables delete even after opening the menu, and hiding the pane closes the menu.
  await user.click(trigger);
  view.rerender(ui({ ...baseChat, running: true }));
  const disabledDelete = screen.getByRole('menuitem', { name: /삭제/ });
  expect(disabledDelete.getAttribute('aria-disabled')).toBe('true');
  expect(disabledDelete.textContent).toContain('작업 중에는 삭제할 수 없습니다. 먼저 중지하세요.');
  await user.click(disabledDelete);
  expect(screen.queryByRole('dialog', { name: '대화 삭제' })).toBeNull();
  expect(calls).toHaveLength(2);

  view.rerender(ui({ ...baseChat, running: true }, false));
  await waitFor(() => expect(screen.queryByRole('menu')).toBeNull());

  // Idle again: delete shows 409 error on first try, then succeeds and navigates to /design.
  view.rerender(ui({ ...baseChat, running: false }, true));
  await user.click(trigger);
  await user.click(screen.getByRole('menuitem', { name: '삭제' }));
  const deleteDialog = screen.getByRole('dialog', { name: '대화 삭제' });
  await user.click(within(deleteDialog).getByRole('button', { name: '삭제' }));
  expect(await within(deleteDialog).findByRole('alert')).toHaveProperty(
    'textContent',
    '작업 중에는 삭제할 수 없습니다. 먼저 중지하세요.',
  );

  await user.click(within(deleteDialog).getByRole('button', { name: '삭제' }));
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
  expect(calls.at(-1)).toEqual({ path: '/design/delete?project=B', body: { chat: 7 } });
  expect(location.pathname).toBe('/design');
  expect(new URLSearchParams(location.search).get('source')).toBe('B');
});

it('uses the Goal room source prefix in its heading and open phone menu through live project updates', async () => {
  const f = readFixture(), user = userEvent.setup();
  window.innerWidth = 390;
  f.seed('A', { project: { id: 'A', prefix: 'AL' } });
  f.seed('B', { project: { id: 'B', prefix: 'BE' } });
  const chat: ContentsChat = { id: 7, project: 'B', goal: 'g', goal_seq: 3, goal_title: '연결 목표', title: 'G-3 · 저장된 제목' };
  render(<ChatHeading chat={chat} project="B" attention={false} active />, { wrapper: f.Wrapper });
  expect(screen.getByRole('heading', { name: 'BE-3 · 연결 목표' })).toBeTruthy();
  const trigger = screen.getByRole('button', { name: '대화 메뉴' });
  await user.click(trigger);
  const menu = screen.getByRole('menu', { name: '대화 메뉴' });
  expect(screen.getAllByText('BE-3 · 연결 목표')).toHaveLength(2);
  act(() => f.store.rows({ source: 'A', project: { id: 'A', prefix: 'WRONG' } }));
  expect(screen.getByRole('heading', { name: 'BE-3 · 연결 목표' })).toBeTruthy();
  act(() => f.store.rows({ source: 'B', project: { id: 'B', prefix: 'BX' } }));
  expect(screen.getByRole('menu', { name: '대화 메뉴' })).toBe(menu);
  expect(screen.getByRole('heading', { name: 'BX-3 · 연결 목표' })).toBeTruthy();
  expect(screen.getAllByText('BX-3 · 연결 목표')).toHaveLength(2);
  expect(f.requests.calls).toHaveLength(0);
});

it('reads Goal room prefix from /api/projects when SSE snapshot omits prefix', async () => {
  const user = userEvent.setup();
  window.innerWidth = 390;
  const f = readFixture(async path => {
    if (path === '/api/projects') return Response.json({ projects: [{ id: 'A', name: 'Alpha', prefix: 'AL' }, { id: 'B', name: 'Beta', prefix: 'WM' }] });
    if (path === '/api/design') return Response.json({ chats: [], projects: [{ id: 'A', name: 'Alpha', prefix: 'AL' }, { id: 'B', name: 'Beta', prefix: 'WM' }] });
    return Response.json({});
  });
  f.seed('B', { project: { id: 'B', name: 'Beta' } });
  const chat: ContentsChat = { id: 7, project: 'B', goal: 'g', goal_seq: 3, goal_title: '연결 목표', title: 'G-3 · 저장된 제목' };
  render(<ConsoleDataProvider store={f.store}><HeaderServices><ChatHeading chat={chat} project="B" attention={false} active /></HeaderServices></ConsoleDataProvider>);
  expect(await screen.findByRole('heading', { name: 'WM-3 · 연결 목표' })).toBeTruthy();
  await user.click(screen.getByRole('button', { name: '대화 메뉴' }));
  expect(screen.getAllByText('WM-3 · 연결 목표')).toHaveLength(2);
});

it('renders safely without ToastProvider when no persisted chat exists', () => {
  const f = readFixture();
  render(<ConsoleDataProvider store={f.store}><ChatHeading chat={undefined} drafts={[]} project="A" attention active /></ConsoleDataProvider>);
  expect(screen.getByRole('heading', { name: 'Goal 대화' })).toBeTruthy();
  expect(screen.getByRole('status').textContent).toBe('답이 필요함');
  expect(screen.queryByRole('button', { name: '대화 메뉴' })).toBeNull();
});

it.each([
  { start: 1000, next: 390 },
  { start: 390, next: 1000 },
])('preserves open draft reader dialog, draft/tab selection, focus, and scroll across width transitions ($start -> $next -> $start)', async ({ start, next }) => {
  const user = userEvent.setup();
  const f = readFixture();
  window.innerWidth = start;
  const chat: ContentsChat = { id: 7, project: 'B', title: 'Goal 대화', goal: 'g-1' };
  const drafts: ContentsDraft[] = [
    { id: 'one', title: '첫 초안', revision: 1, ready: false, body: { design: '첫 설계', tasks: [{ id: 'a', title: '작업 A' }] } },
    { id: 'two', title: '둘째 초안', revision: 2, ready: true, body: { design: '둘째 설계', tasks: [{ id: 'b', title: '작업 B' }] } },
  ];

  render(
    <>
      <ChatHeading chat={chat} drafts={drafts} project="B" attention={false} active showDraftTrigger />
    </>,
    { wrapper: f.Wrapper },
  );

  // On phone (< 689px), the header stays on a single row with no separate meta row.
  if (start < 689) expect(document.querySelector('.chat-heading-meta')).toBeNull();

  await user.click(screen.getByRole('button', { name: '초안 전체 보기' }));
  const dialog = screen.getByRole('dialog', { name: '초안 전체 보기' });
  await user.click(within(dialog).getByRole('button', { name: 'two · 둘째 초안' }));
  const jsonTab = within(dialog).getByRole('tab', { name: 'JSON' });
  await user.click(jsonTab);
  jsonTab.focus();
  const body = dialog.querySelector('.surface-dialog-body') as HTMLElement;
  body.scrollTop = 120;

  // Crossing the 689px phone breakpoint keeps the exact dialog, selection, tab, focus, and scroll.
  setWidth(next);
  expect(screen.getByRole('dialog', { name: '초안 전체 보기' })).toBe(dialog);
  expect(within(dialog).getByText('초안 r2')).toBeTruthy();
  expect(within(dialog).getByRole('button', { name: 'two · 둘째 초안' }).getAttribute('aria-pressed')).toBe('true');
  expect(within(dialog).getByRole('tab', { name: 'JSON' }).getAttribute('aria-selected')).toBe('true');
  expect(document.activeElement).toBe(jsonTab);
  expect(body.scrollTop).toBe(120);
  if (next < 689) expect(document.querySelector('.chat-heading-meta')).toBeNull();

  // Returning to the original width also preserves every reading state.
  setWidth(start);
  expect(screen.getByRole('dialog', { name: '초안 전체 보기' })).toBe(dialog);
  expect(within(dialog).getByRole('tab', { name: 'JSON' }).getAttribute('aria-selected')).toBe('true');
  expect(document.activeElement).toBe(jsonTab);
  expect(body.scrollTop).toBe(120);
});

it('restores focus to the chat menu trigger after modal inert cleanup with requestAnimationFrame held, and skips restore on delete navigation or inactive pane', async () => {
  const user = userEvent.setup();
  const f = readFixture(async () => Response.json({ chat: 7 }));
  const chat: ContentsChat = { id: 7, project: 'B', title: '포커스 대화', mode: 'sandbox', folders: [] };
  const ui = (active = true) => <ChatHeading chat={chat} drafts={[]} project="B" attention={false} active={active} />;
  const view = render(ui(true), { wrapper: f.Wrapper });
  const trigger = screen.getByRole('button', { name: '대화 메뉴' });
  const origRaf = window.requestAnimationFrame, origCancelRaf = window.cancelAnimationFrame;
  window.requestAnimationFrame = () => 1;
  window.cancelAnimationFrame = () => {};
  try {
    // Scope: Escape, cancel, and confirm each restore focus immediately after modal inert cleanup.
    await user.click(trigger);
    await user.click(screen.getByRole('menuitem', { name: '설정' }));
    await user.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(document.activeElement).toBe(trigger);

    await user.click(trigger);
    await user.click(screen.getByRole('menuitem', { name: '설정' }));
    await user.click(within(screen.getByRole('dialog', { name: '대화 설정' })).getByRole('button', { name: '취소' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(document.activeElement).toBe(trigger);

    await user.click(trigger);
    await user.click(screen.getByRole('menuitem', { name: '설정' }));
    await user.click(within(screen.getByRole('dialog', { name: '대화 설정' })).getByRole('button', { name: '저장' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(document.activeElement).toBe(trigger);

    // Reset: cancel and confirm restore focus immediately.
    await user.click(trigger);
    await user.click(screen.getByRole('menuitem', { name: '초기화' }));
    await user.click(within(screen.getByRole('dialog', { name: '대화 초기화' })).getByRole('button', { name: '초기화' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(document.activeElement).toBe(trigger);

    // Inactive pane: closing skips focus restore and does not replay it when becoming active later.
    await user.click(trigger);
    await user.click(screen.getByRole('menuitem', { name: '초기화' }));
    const focusSpy = vi.spyOn(trigger, 'focus');
    view.rerender(ui(false));
    await user.click(within(screen.getByRole('dialog', { name: '대화 초기화' })).getByRole('button', { name: '취소' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(focusSpy).not.toHaveBeenCalled();
    expect(document.activeElement).not.toBe(trigger);
    view.rerender(ui(true));
    expect(focusSpy).not.toHaveBeenCalled();

    // Delete confirm navigates away and skips restoring focus to the deleted chat's menu trigger.
    await user.click(trigger);
    await user.click(screen.getByRole('menuitem', { name: '삭제' }));
    focusSpy.mockClear();
    await user.click(within(screen.getByRole('dialog', { name: '대화 삭제' })).getByRole('button', { name: '삭제' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(location.pathname).toBe('/design');
    expect(focusSpy).not.toHaveBeenCalled();
    expect(document.activeElement).not.toBe(trigger);
  } finally {
    window.requestAnimationFrame = origRaf;
    window.cancelAnimationFrame = origCancelRaf;
  }
});

it('projects unlinked designing chat title and menu into Shell header bar while keeping Goal-linked chat heading inside chat pane', async () => {
  const user = userEvent.setup();
  const f = readFixture(async path => {
    if (path === '/api/projects') return Response.json({ projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }] });
    if (path === '/api/design') return Response.json({ chats: [], projects: [{ id: 'A' }, { id: 'B' }] });
    if (path === '/api/quotas') return Response.json([]);
    return Response.json({});
  });
  const unlinked: ContentsChat = { id: 7, project: 'B', title: '설계 중 대화 제목', uncached: 400, cached: 100, output: 50 };
  const linked: ContentsChat = { id: 8, project: 'B', goal: 'g-1', goal_seq: 1, goal_title: '연결 Goal', title: 'G-1 · 연결 Goal' };

  const view = render(
    <ConsoleDataProvider store={f.store}>
      <HeaderServices>
        <Shell header={<Header />}>
          <main><ChatHeading chat={unlinked} drafts={[]} project="B" attention={false} active /></main>
        </Shell>
      </HeaderServices>
    </ConsoleDataProvider>,
  );

  const banner = within(screen.getByRole('banner'));
  const main = within(screen.getByRole('main'));
  expect(await banner.findByRole('heading', { name: '설계 중 대화 제목', level: 1 })).toBeTruthy();
  const menuTrigger = banner.getByRole('button', { name: '대화 메뉴' });
  expect(main.queryByRole('heading', { name: '설계 중 대화 제목' })).toBeNull();
  expect(main.queryByRole('button', { name: '대화 메뉴' })).toBeNull();
  await user.click(menuTrigger);
  expect(screen.getByRole('menuitem', { name: '설정' })).toBeTruthy();
  await user.keyboard('{Escape}');

  view.rerender(
    <ConsoleDataProvider store={f.store}>
      <HeaderServices>
        <Shell header={<Header />}>
          <main><ChatHeading chat={linked} drafts={[]} project="B" attention={false} active showDraftTrigger /></main>
        </Shell>
      </HeaderServices>
    </ConsoleDataProvider>,
  );
  expect(main.getByRole('heading', { name: 'G-1 · 연결 Goal' })).toBeTruthy();
  expect(main.getByRole('button', { name: '대화 메뉴' })).toBeTruthy();
  expect(banner.queryByRole('button', { name: '대화 메뉴' })).toBeNull();
});
