import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import type { ReactNode } from 'react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import { applyLanguage } from '../../../app/language';
import { deferred } from '../../chat-files/test-helpers';
import { readFixture } from '../../workspace/test-harness';
import { ConsoleDataProvider } from '../../../data';
import { Header } from '../../../header/Header';
import { HeaderServices } from '../../../header/HeaderServices';
import { HeaderBarSlot, HeaderNoticeSlot, HeaderToolsProvider } from '../../../header/HeaderTools';
import { Shell } from '../../../shell/Shell';
import { ChatHeading } from './ChatHeading';
import type { ContentsChat, ContentsDraft } from './types';

function setWidth(width: number) {
  window.innerWidth = width;
  act(() => { window.dispatchEvent(new Event('resize')); });
}
/** The page header bar host and the chat pane below it. */
function Bar({ children }: { children: ReactNode }) {
  return <HeaderToolsProvider>
    <header><HeaderBarSlot /><HeaderNoticeSlot /></header>
    <main>{children}</main>
  </HeaderToolsProvider>;
}
function withBar(f: ReturnType<typeof readFixture>) {
  return { wrapper: ({ children }: { children: ReactNode }) => <f.Wrapper><Bar>{children}</Bar></f.Wrapper> };
}
const banner = () => within(screen.getByRole('banner'));
const pane = () => within(screen.getByRole('main'));
const items = () => screen.getAllByRole('menuitem').map(node => node.textContent);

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

it('puts a Goal room\'s attention, draft reader and chat menu in the header bar, with no heading, avatar or usage in the pane', async () => {
  const user = userEvent.setup();
  const f = readFixture();
  const chat: ContentsChat = { id: 7, project: 'B', goal: 'g-1', goal_seq: 1, title: 'G-1 · 연결', uncached: 1000, cached: 500, output: 250 };
  const drafts: ContentsDraft[] = [
    { id: 'one', title: '등록됨', revision: 2, ready: true, goal_id: 'g-one', body: { design: '설계', tasks: [] } },
  ];
  render(<ChatHeading chat={chat} drafts={drafts} project="B" attention showDraftTrigger />, withBar(f));

  expect(pane().queryByRole('heading')).toBeNull();
  expect(pane().queryByRole('img')).toBeNull();
  expect(screen.queryByText(/누적 사용량/)).toBeNull();
  expect(banner().queryByRole('heading')).toBeNull();
  expect(banner().getByText('답이 필요함').getAttribute('role')).toBe('status');
  expect(banner().getByRole('button', { name: '초안 전체 보기' })).toBeTruthy();
  const trigger = banner().getByRole('button', { name: '대화 메뉴' });

  await user.click(trigger);
  expect(items()).toEqual(['Goal g-one 확인', '설정', '압축', '초기화', '삭제']);
  const goalItem = screen.getByRole('menuitem', { name: 'Goal g-one 확인' });
  expect(goalItem.getAttribute('href')).toBe('/goal/g-one?project=A&source=B');
  await choose(goalItem);
  expect(location.pathname).toBe('/goal/g-one');
  expect(new URLSearchParams(location.search).get('project')).toBe('A');
  expect(new URLSearchParams(location.search).get('source')).toBe('B');
  expect(f.requests.calls).toHaveLength(0);
});

it('titles a designing chat in the header bar without an avatar, names a new chat "새 Goal 대화" and reads the title in the phone menu', async () => {
  const user = userEvent.setup();
  const f = readFixture();
  const chat: ContentsChat = { id: 7, project: 'B', title: '긴 설계 대화 제목', uncached: 1000, cached: 500, output: 250 };
  const view = render(<ChatHeading chat={chat} drafts={[]} project="B" attention={false} />, withBar(f));
  expect(banner().getByRole('heading', { name: '긴 설계 대화 제목', level: 1 })).toBeTruthy();
  expect(banner().queryByRole('img')).toBeNull();
  expect(pane().queryByRole('heading')).toBeNull();

  setWidth(390);
  await user.click(banner().getByRole('button', { name: '대화 메뉴' }));
  expect(screen.getAllByText('긴 설계 대화 제목')).toHaveLength(2);
  expect(screen.queryByText(/누적 사용량/)).toBeNull();
  expect(items()).toEqual(['설정', '압축', '초기화', '삭제']);

  view.rerender(<ChatHeading drafts={[]} project="B" attention={false} blank />);
  expect(banner().getByRole('heading', { name: '새 Goal 대화', level: 1 })).toBeTruthy();
  expect(banner().queryByRole('button', { name: '대화 메뉴' })).toBeNull();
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
  const ui = (chat: ContentsChat) => <ChatHeading chat={chat} drafts={[]} project="B" attention={false} />;

  const view = render(ui(baseChat), withBar(f));
  const trigger = screen.getByRole('button', { name: '대화 메뉴' });
  await user.click(trigger);
  await choose(screen.getByRole('menuitem', { name: '설정' }));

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
  const ui = (chat: ContentsChat) => <ChatHeading chat={chat} drafts={[]} project="B" attention={false} />;

  const view = render(ui(baseChat), withBar(f));
  const trigger = screen.getByRole('button', { name: '대화 메뉴' });

  // Compact runs immediately without a dialog and sends a single POST.
  await user.click(trigger);
  await choose(screen.getByRole('menuitem', { name: '압축' }));
  await waitFor(() => expect(calls).toEqual([{ path: '/design/compact?project=B', body: { chat: 7 } }]));
  expect(screen.queryByRole('dialog')).toBeNull();

  // Reset opens dialog; cancel does not POST; confirm posts /design/reset.
  await user.click(trigger);
  await choose(screen.getByRole('menuitem', { name: '초기화' }));
  await user.click(screen.getByRole('button', { name: '취소' }));
  expect(calls).toHaveLength(1);
  await waitFor(() => expect(document.activeElement).toBe(trigger));

  await user.click(trigger);
  await choose(screen.getByRole('menuitem', { name: '초기화' }));
  await user.click(within(screen.getByRole('dialog', { name: '대화 초기화' })).getByRole('button', { name: '초기화' }));
  await waitFor(() => expect(calls).toHaveLength(2));
  expect(calls[1]).toEqual({ path: '/design/reset?project=B', body: { chat: 7 } });

  // Live running state disables delete with its reason even after opening the menu.
  await user.click(trigger);
  view.rerender(ui({ ...baseChat, running: true }));
  const disabledDelete = screen.getByRole('menuitem', { name: /삭제/ });
  expect(disabledDelete.getAttribute('aria-disabled')).toBe('true');
  expect(disabledDelete.textContent).toContain('작업 중에는 삭제할 수 없습니다. 먼저 중지하세요.');
  await choose(disabledDelete);
  expect(screen.queryByRole('dialog', { name: '대화 삭제' })).toBeNull();
  expect(calls).toHaveLength(2);
  await user.keyboard('{Escape}');

  // Idle again: delete shows 409 error on first try, then succeeds and navigates to /design.
  view.rerender(ui({ ...baseChat, running: false }));
  await user.click(trigger);
  await choose(screen.getByRole('menuitem', { name: '삭제' }));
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

it('uses the chat source prefix in its header title and phone menu through live project updates', async () => {
  const f = readFixture(), user = userEvent.setup();
  window.innerWidth = 390;
  f.seed('A', { project: { id: 'A', prefix: 'AL' } });
  f.seed('B', { project: { id: 'B', prefix: 'BE' } });
  const chat: ContentsChat = { id: 7, project: 'B', goal: 'g', goal_seq: 3, goal_title: '연결 목표', title: 'G-3 · 저장된 제목' };
  render(<ChatHeading chat={chat} project="B" attention={false} />, withBar(f));
  expect(banner().getByRole('heading', { name: 'BE-3 · 연결 목표' })).toBeTruthy();
  await user.click(screen.getByRole('button', { name: '대화 메뉴' }));
  expect(screen.getAllByText('BE-3 · 연결 목표')).toHaveLength(2);
  act(() => f.store.rows({ source: 'A', project: { id: 'A', prefix: 'WRONG' } }));
  expect(banner().getByRole('heading', { name: 'BE-3 · 연결 목표' })).toBeTruthy();
  act(() => f.store.rows({ source: 'B', project: { id: 'B', prefix: 'BX' } }));
  expect(banner().getByRole('heading', { name: 'BX-3 · 연결 목표' })).toBeTruthy();
  expect(screen.getAllByText('BX-3 · 연결 목표')).toHaveLength(2);
  expect(f.requests.calls).toHaveLength(0);
});

it('reads the chat prefix from /api/projects when SSE snapshot omits prefix', async () => {
  const f = readFixture(async path => {
    if (path === '/api/projects') return Response.json({ projects: [{ id: 'A', name: 'Alpha', prefix: 'AL' }, { id: 'B', name: 'Beta', prefix: 'WM' }] });
    if (path === '/api/design') return Response.json({ chats: [], projects: [{ id: 'A', name: 'Alpha', prefix: 'AL' }, { id: 'B', name: 'Beta', prefix: 'WM' }] });
    return Response.json({});
  });
  f.seed('B', { project: { id: 'B', name: 'Beta' } });
  const chat: ContentsChat = { id: 7, project: 'B', goal: 'g', goal_seq: 3, goal_title: '연결 목표', title: 'G-3 · 저장된 제목' };
  render(<ConsoleDataProvider store={f.store}><HeaderServices><Bar>
    <ChatHeading chat={chat} project="B" attention={false} />
  </Bar></HeaderServices></ConsoleDataProvider>);
  expect(await banner().findByRole('heading', { name: 'WM-3 · 연결 목표' })).toBeTruthy();
});

it('renders safely without ToastProvider when no persisted chat exists', () => {
  const f = readFixture();
  render(<ConsoleDataProvider store={f.store}><Bar>
    <ChatHeading chat={undefined} drafts={[]} project="A" attention />
  </Bar></ConsoleDataProvider>);
  expect(banner().getByRole('heading', { name: 'Goal 대화' })).toBeTruthy();
  expect(banner().getByRole('status').textContent).toBe('답이 필요함');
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

  render(<ChatHeading chat={chat} drafts={drafts} project="B" attention={false} showDraftTrigger />, withBar(f));

  await user.click(banner().getByRole('button', { name: '초안 전체 보기' }));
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

  // Returning to the original width also preserves every reading state.
  setWidth(start);
  expect(screen.getByRole('dialog', { name: '초안 전체 보기' })).toBe(dialog);
  expect(within(dialog).getByRole('tab', { name: 'JSON' }).getAttribute('aria-selected')).toBe('true');
  expect(document.activeElement).toBe(jsonTab);
  expect(body.scrollTop).toBe(120);
});

it('restores focus to the chat menu trigger after modal inert cleanup with requestAnimationFrame held', async () => {
  const user = userEvent.setup();
  const f = readFixture(async () => Response.json({ chat: 7 }));
  const chat: ContentsChat = { id: 7, project: 'B', title: '포커스 대화', mode: 'sandbox', folders: [] };
  render(<ChatHeading chat={chat} drafts={[]} project="B" attention={false} />, withBar(f));
  const trigger = screen.getByRole('button', { name: '대화 메뉴' });
  const open = async (row: string) => { await user.click(trigger); await choose(screen.getByRole('menuitem', { name: row })); };
  // The menu itself may animate; frames are held only while the dialog closes.
  const closeHeld = async (close: () => Promise<void>) => {
    const origRaf = window.requestAnimationFrame, origCancelRaf = window.cancelAnimationFrame;
    window.requestAnimationFrame = () => 1;
    window.cancelAnimationFrame = () => {};
    try {
      await close();
      await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    } finally {
      window.requestAnimationFrame = origRaf;
      window.cancelAnimationFrame = origCancelRaf;
    }
    expect(document.activeElement).toBe(trigger);
  };
  const press = (dialog: string, button: string) => () => user.click(within(screen.getByRole('dialog', { name: dialog })).getByRole('button', { name: button }));

  // Scope: Escape, cancel, and confirm each restore focus immediately after modal inert cleanup.
  await open('설정');
  await closeHeld(() => user.keyboard('{Escape}'));
  await open('설정');
  await closeHeld(press('대화 설정', '취소'));
  await open('설정');
  await closeHeld(press('대화 설정', '저장'));
  // Reset: confirm restores focus immediately.
  await open('초기화');
  await closeHeld(press('대화 초기화', '초기화'));});

it('projects designing and Goal-linked chats into the Shell header bar, leaving the chat pane without a heading or menu', async () => {
  const f = readFixture(async path => {
    if (path === '/api/projects') return Response.json({ projects: [{ id: 'A', name: 'Alpha' }, { id: 'B', name: 'Beta' }] });
    if (path === '/api/design') return Response.json({ chats: [], projects: [{ id: 'A' }, { id: 'B' }] });
    if (path === '/api/quotas') return Response.json([]);
    return Response.json({});
  });
  const unlinked: ContentsChat = { id: 7, project: 'B', title: '설계 중 대화 제목', uncached: 400, cached: 100, output: 50 };
  const linked: ContentsChat = { id: 8, project: 'B', goal: 'g-1', goal_seq: 1, goal_title: '연결 Goal', title: 'G-1 · 연결 Goal' };
  const shell = (heading: ReactNode) => <ConsoleDataProvider store={f.store}><HeaderServices>
    <Shell header={<Header />}><main>{heading}</main></Shell>
  </HeaderServices></ConsoleDataProvider>;

  const view = render(shell(<ChatHeading chat={unlinked} drafts={[]} project="B" attention={false} />));
  expect(await banner().findByRole('heading', { name: '설계 중 대화 제목', level: 1 })).toBeTruthy();
  expect(banner().getByRole('button', { name: '대화 메뉴' })).toBeTruthy();
  expect(pane().queryByRole('heading')).toBeNull();
  expect(pane().queryByRole('button', { name: '대화 메뉴' })).toBeNull();

  view.rerender(shell(<ChatHeading chat={linked} drafts={[]} project="B" attention={false} showDraftTrigger />));
  expect(banner().queryByRole('heading', { name: 'G-1 · 연결 Goal' })).toBeNull();
  expect(banner().getByRole('button', { name: '대화 메뉴' })).toBeTruthy();
  expect(pane().queryByRole('button', { name: '대화 메뉴' })).toBeNull();
});
