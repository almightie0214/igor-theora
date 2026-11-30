import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it } from 'vitest';
import type { ReactNode } from 'react';
import { applyLanguage } from '../app/language';
import { CurrentProjectContext } from '../app/navigation';
import { applyThemeValue } from '../app/theme';
import { ApiClient, ConsoleDataProvider, ConsoleStore } from '../data';
import type { Fetch } from '../data';
import { base, deferred } from '../data/test-helpers';
import { HeaderServices } from '../header/HeaderServices';
import { Shell } from './Shell';

const initialWidth = window.innerWidth;

async function resizeTo(width: number) {
  await act(async () => {
    window.innerWidth = width;
    window.dispatchEvent(new Event('resize'));
  });
}

function defaultQuotas() {
  return [
    {
      key: 'codex',
      rank: 1,
      name: 'alpha@example.invalid',
      provider: 'codex',
      connected: true,
      state: 'active',
      plan: 'Pro',
      credits: 0,
      observed_at: '2026-01-01T00:00:00Z',
      windows: [{ label: '5h', used_percent: 37, resets_at: '2099-01-01T00:00:00Z' }],
    },
  ];
}

function mountSideMenu(options: {
  fetcher?: Fetch;
  children?: ReactNode;
  engine?: Record<string, unknown>;
  quotas?: unknown[];
  width?: number;
  path?: string;
} = {}) {
  const {
    fetcher,
    children = <main />,
    engine = {
      state: 'running',
      revision: 'rev1',
      ui_revision: 'ui1',
      restarts: 0,
      last_exit: 0,
      pid: 42,
      projects: [{ name: 'Alpha', status: 'running', observation: { background: [{ stage: 'wiki', run: 7 }] } }],
    },
    quotas = defaultQuotas(),
    width = 1440,
    path = '/tasks',
  } = options;
  window.innerWidth = width;
  window.dispatchEvent(new Event('resize'));
  window.history.replaceState({}, '', path);

  const calls: { path: string; init: RequestInit }[] = [];
  let reloads = 0;
  const api = new ApiClient(async (requestPath, init) => {
    calls.push({ path: requestPath, init });
    if (requestPath === '/api/projects') return Response.json({ projects: [{ id: 'A', name: 'Alpha' }] });
    if (requestPath === '/api/design' && init.method !== 'POST') return Response.json({ projects: [{ id: 'A' }], chats: [] });
    if (requestPath === '/api/quotas' && init.method !== 'POST') return Response.json(quotas);
    if (fetcher) return fetcher(requestPath, init);
    return Response.json({});
  });
  const store = new ConsoleStore(api);
  const initial = base('A');
  initial.sources[0].snapshot = {
    ...initial.sources[0].snapshot,
    engine,
    providers: [{ id: 'codex', name: 'Codex' }],
  };
  store.base(initial);
  store.setVisible(true);

  const view = render(
    <ConsoleDataProvider store={store}>
      <CurrentProjectContext value="A">
        <HeaderServices reload={() => { reloads++; }}>
          <Shell>{children}</Shell>
        </HeaderServices>
      </CurrentProjectContext>
    </ConsoleDataProvider>,
  );
  const posts = () => calls.filter(call => call.init.method === 'POST');
  return { store, calls, posts, reloads: () => reloads, ...view };
}

beforeEach(() => {
  applyThemeValue({ base: 'light', scheme: 'light', vars: {} });
  applyLanguage({
    langCode: 'ko',
    languages: [
      { code: 'ko', name: '한국어' },
      { code: 'en', name: 'English' },
      { code: 'ja', name: '日本語' },
      { code: 'zh-CN', name: '简体中文' },
      { code: 'zh-TW', name: '繁體中文' },
    ],
    t: (id, ...args) => id.replace(/\{(\d+)\}/g, (_, index: string) => String(args[Number(index)])),
  });
});

afterEach(async () => {
  localStorage.clear();
  window.history.replaceState(null, '', '/');
  await resizeTo(initialWidth);
});

it('shows engine status and first quota in the closed footer button and exposes all seven menu groups when opened', async () => {
  const user = userEvent.setup();
  const f = mountSideMenu();
  const nav = screen.getByRole('navigation', { name: '탐색' });

  const trigger = await within(nav).findByRole('button', { name: /엔진 실행 중 · Codex · al\*\*\*@example\.invalid · 37% · 5h/ });
  expect(trigger.textContent).toContain('엔진 실행 중');
  expect(trigger.textContent).toContain('37% · 5h');
  expect(f.calls.filter(call => call.path === '/api/quotas')).toHaveLength(1);
  expect(f.calls.filter(call => call.path === '/quota/refresh')).toHaveLength(0);
  // Closed popover must not leak hidden fallback close buttons into <nav>.
  expect(nav.querySelector('[data-astryx-popover-fallback-close]')).toBeNull();

  await user.click(trigger);
  const dialog = await screen.findByRole('dialog', { name: '메뉴' });
  expect(dialog.querySelector('[data-astryx-popover-fallback-close]')).not.toBeNull();
  await waitFor(() => expect(f.calls.filter(call => call.path === '/quota/refresh')).toHaveLength(1));
  expect(f.calls.filter(call => call.path === '/api/quotas')).toHaveLength(1);

  // ① Engine, Usage, Projects, Compare, Settings, Theme, Language are all present.
  expect(within(dialog).getByRole('button', { name: '엔진 끄기' })).toBeTruthy();
  expect(within(dialog).getByRole('button', { name: 'UI 재시작' })).toBeTruthy();
  expect(within(dialog).getByText(/사서 · run 7/)).toBeTruthy();
  expect(within(dialog).getByText(/37%/)).toBeTruthy();
  expect(within(dialog).getByRole('link', { name: '사용량 자세히' }).getAttribute('href')).toBe('/usage');
  expect(within(dialog).getByRole('link', { name: '프로젝트' }).getAttribute('href')).toBe('/projects');
  expect(within(dialog).getByRole('link', { name: '비교' }).getAttribute('href')).toBe('/compare');
  expect(within(dialog).getByRole('link', { name: '설정' }).getAttribute('href')).toBe('/settings');
  expect(within(dialog).getByRole('button', { name: /테마/ })).toBeTruthy();
  expect(within(dialog).getByRole('button', { name: /언어/ })).toBeTruthy();

  await user.click(within(dialog).getByRole('link', { name: '사용량 자세히' }));
  expect(location.pathname).toBe('/usage');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '메뉴' })).toBeNull());
});

it('confirms engine stop once and explains blocked UI restart while engine start is pending', async () => {
  const user = userEvent.setup();
  const startReply = deferred<Response>();
  const f = mountSideMenu({
    fetcher: async path => (path === '/engine/start' ? startReply.promise : Response.json({})),
  });
  const nav = screen.getByRole('navigation', { name: '탐색' });
  const trigger = () => within(nav).getByRole('button', { name: /엔진|켜는 중|끄는 중/ });
  const toasts = () => screen.getByRole('region', { name: '알림' });

  // ② Engine stop requires confirmation and posts /engine/stop once.
  await user.click(trigger());
  const dialog = await screen.findByRole('dialog', { name: '메뉴' });
  await user.click(within(dialog).getByRole('button', { name: '엔진 끄기' }));
  expect(f.posts().filter(call => call.path === '/engine/stop')).toHaveLength(0);

  const confirmDialog = await screen.findByRole('dialog', { name: '엔진 끄기' });
  await user.click(within(confirmDialog).getByRole('button', { name: '엔진 끄기' }));
  await waitFor(() => expect(f.posts().filter(call => call.path === '/engine/stop')).toHaveLength(1));

  // Transition to stopped, start engine, then attempt UI restart while engine-start is pending.
  act(() => f.store.rows({ source: 'A', engine: { state: 'stopped' } }));
  await waitFor(() => expect(trigger().textContent).toContain('엔진 꺼짐'));

  await user.click(trigger());
  await user.click(within(await screen.findByRole('dialog', { name: '메뉴' })).getByRole('button', { name: '엔진 켜기' }));
  expect(f.posts().map(call => call.path)).toEqual(['/quota/refresh', '/engine/stop', '/engine/start']);
  expect(trigger().textContent).toContain('켜는 중…');

  await user.click(trigger());
  const whileStarting = await screen.findByRole('dialog', { name: '메뉴' });
  expect(within(whileStarting).getByRole('button', { name: '켜는 중…' }).getAttribute('aria-disabled')).toBe('true');
  await user.click(within(whileStarting).getByRole('button', { name: 'UI 재시작' }));
  expect(f.posts().filter(call => call.path === '/ui/restart')).toHaveLength(0);
  const conflict = within(toasts()).getByRole('alert');
  expect(conflict.textContent).toContain('엔진 켜기 진행 중에는 UI 재시작 동작을 실행할 수 없습니다.');

  await act(async () => startReply.resolve(Response.json({})));
  act(() => f.store.rows({ source: 'A', engine: { state: 'running' } }));
  expect(trigger().textContent).toContain('엔진 실행 중');
  expect(within(toasts()).getByRole('alert').textContent).toContain('엔진 켜기 진행 중에는 UI 재시작 동작을 실행할 수 없습니다.');
});

it('confirms language change while editing, preserves draft on Escape, and sends one request on confirm', async () => {
  const user = userEvent.setup();
  const response = deferred<Response>();
  const f = mountSideMenu({
    fetcher: async path => (path === '/settings/language' ? response.promise : Response.json({})),
    children: <main><textarea aria-label="작성" /></main>,
  });
  const nav = screen.getByRole('navigation', { name: '탐색' });
  const field = screen.getByRole('textbox', { name: '작성' }) as HTMLTextAreaElement;
  await user.type(field, '남길 글');
  field.setSelectionRange(1, 3, 'backward');

  const pickEnglish = async () => {
    await user.click(within(nav).getByRole('button', { name: /엔진 실행 중/ }));
    const dialog = await screen.findByRole('dialog', { name: '메뉴' });
    await user.click(within(dialog).getByRole('button', { name: /언어/ }));
    expect(within(dialog).getAllByRole('menuitemradio')).toHaveLength(5);
    expect(within(dialog).getByRole('menuitemradio', { name: '한국어' }).getAttribute('aria-checked')).toBe('true');
    await user.click(within(dialog).getByRole('menuitemradio', { name: 'English' }));
  };

  // ③ Dirty edit requires confirmation; Escape cancels without POST and keeps draft + selection.
  await pickEnglish();
  expect(await screen.findByRole('dialog', { name: '언어 변경' })).toBeTruthy();
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '언어 변경' })).toBeNull());
  expect(f.posts().filter(call => call.path === '/settings/language')).toHaveLength(0);
  expect(field.value).toBe('남길 글');
  expect(field.selectionDirection).toBe('backward');

  // Confirming sends exactly one /settings/language POST and reloads only after acknowledgement.
  await pickEnglish();
  const confirm = await screen.findByRole('dialog', { name: '언어 변경' });
  await user.click(within(confirm).getByRole('button', { name: '변경' }));
  const langPosts = f.posts().filter(call => call.path === '/settings/language');
  expect(langPosts.map(call => [call.path, JSON.parse(String(call.init.body))])).toEqual([['/settings/language', { language: 'en' }]]);
  expect(f.reloads()).toBe(0);
  await act(async () => response.resolve(Response.json({})));
  await waitFor(() => expect(f.reloads()).toBe(1));
});

it('navigates language items with Arrow, Home and End keys, dismisses on Escape without posting, and selects with Enter', async () => {
  const user = userEvent.setup();
  const response = deferred<Response>();
  const f = mountSideMenu({
    fetcher: async path => (path === '/settings/language' ? response.promise : Response.json({})),
  });
  const nav = screen.getByRole('navigation', { name: '탐색' });
  const trigger = () => within(nav).getByRole('button', { name: /엔진 실행 중/ });

  await user.click(trigger());
  const dialog = await screen.findByRole('dialog', { name: '메뉴' });
  await user.click(within(dialog).getByRole('button', { name: /언어/ }));

  // Tab moves from Back into the React Aria menu at 한국어, then Arrow/End/Home navigate items.
  await user.tab();
  expect(document.activeElement).toBe(within(dialog).getByRole('menuitemradio', { name: '한국어' }));
  await user.keyboard('{ArrowDown}');
  expect(document.activeElement).toBe(within(dialog).getByRole('menuitemradio', { name: 'English' }));
  await user.keyboard('{End}');
  expect(document.activeElement).toBe(within(dialog).getByRole('menuitemradio', { name: '繁體中文' }));
  await user.keyboard('{Home}');
  expect(document.activeElement).toBe(within(dialog).getByRole('menuitemradio', { name: '한국어' }));

  // Escape closes the menu without posting and returns focus to the menu trigger.
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '메뉴' })).toBeNull());
  await waitFor(() => expect(document.activeElement).toBe(trigger()));
  expect(f.posts().filter(call => call.path === '/settings/language')).toHaveLength(0);

  // Reopen, move to English with ArrowDown, and confirm with Enter -> single POST + reload after ack.
  await user.click(trigger());
  const reopened = await screen.findByRole('dialog', { name: '메뉴' });
  await user.click(within(reopened).getByRole('button', { name: /언어/ }));
  await user.tab();
  await user.keyboard('{ArrowDown}{Enter}');
  const langPosts = f.posts().filter(call => call.path === '/settings/language');
  expect(langPosts.map(call => [call.path, JSON.parse(String(call.init.body))])).toEqual([['/settings/language', { language: 'en' }]]);
  expect(f.reloads()).toBe(0);
  await act(async () => response.resolve(Response.json({})));
  await waitFor(() => expect(f.reloads()).toBe(1));
});

it('updates data-palette when picking a theme and restores preview when dismissing without selection', async () => {
  const user = userEvent.setup();
  mountSideMenu();
  const nav = screen.getByRole('navigation', { name: '탐색' });
  const trigger = () => within(nav).getByRole('button', { name: /엔진 실행 중/ });

  // Preview a theme then back out without selecting -> data-palette stays light.
  await user.click(trigger());
  const dialog = await screen.findByRole('dialog', { name: '메뉴' });
  await user.click(within(dialog).getByRole('button', { name: /테마/ }));
  const darkCard = within(dialog).getByRole('button', { name: '기본 다크' });
  await user.hover(darkCard);
  expect(document.documentElement.dataset.palette).toBe('dark');
  await user.click(within(dialog).getByRole('button', { name: '뒤로' }));
  expect(document.documentElement.dataset.palette).toBe('light');

  // ④ Selecting a theme updates data-palette, data-scheme, and localStorage and closes the menu.
  await user.click(within(dialog).getByRole('button', { name: /테마/ }));
  await user.click(within(dialog).getByRole('button', { name: '기본 다크' }));
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '메뉴' })).toBeNull());
  expect(document.documentElement.dataset).toMatchObject({ palette: 'dark', scheme: 'dark' });
  expect(localStorage.getItem('theme')).toBe('dark');
});

it('opens the same menu from the collapsed sidebar icon and returns focus to the trigger on Escape', async () => {
  const user = userEvent.setup();
  mountSideMenu();
  const nav = screen.getByRole('navigation', { name: '탐색' });

  await user.click(within(nav).getByRole('button', { name: '사이드바 접기' }));
  const collapsedTrigger = await within(nav).findByRole('button', { name: /엔진 실행 중 · Codex · al\*\*\*@example\.invalid · 37% · 5h/ });
  expect(collapsedTrigger.dataset.compact).toBe('true');

  // ⑤ Open from collapsed rail, verify menu content, press Escape -> focus returns to trigger.
  await user.click(collapsedTrigger);
  const dialog = await screen.findByRole('dialog', { name: '메뉴' });
  expect(within(dialog).getByRole('button', { name: '엔진 끄기' })).toBeTruthy();
  expect(within(dialog).getByRole('link', { name: '사용량 자세히' })).toBeTruthy();
  expect(within(dialog).getByRole('link', { name: '설정' })).toBeTruthy();
  expect(within(dialog).getByRole('button', { name: /테마/ })).toBeTruthy();
  expect(within(dialog).getByRole('button', { name: /언어/ })).toBeTruthy();

  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '메뉴' })).toBeNull());
  await waitFor(() => expect(document.activeElement).toBe(collapsedTrigger));
});

it('keeps the bottom menu reachable inside the phone drawer and closes the drawer cleanly before engine stop confirmation', async () => {
  const user = userEvent.setup();
  const f = mountSideMenu({ width: 390 });
  const toggle = screen.getByRole('button', { name: '탐색 열기' });

  await user.click(toggle);
  const drawer = await screen.findByRole('dialog', { name: '탐색' }) as HTMLDialogElement;
  const trigger = await within(drawer).findByRole('button', { name: /엔진 실행 중 · Codex · al\*\*\*@example\.invalid · 37% · 5h/ });
  await user.click(trigger);

  const menu = await screen.findByRole('dialog', { name: '메뉴' });
  await user.click(within(menu).getByRole('button', { name: '엔진 끄기' }));
  expect(drawer.open).toBe(false);

  const confirmDialog = await screen.findByRole('dialog', { name: '엔진 끄기' });
  await user.click(within(confirmDialog).getByRole('button', { name: '엔진 끄기' }));
  await waitFor(() => expect(f.posts().filter(call => call.path === '/engine/stop')).toHaveLength(1));
});

it('closes the phone drawer before UI restart so a later ui_page reload confirmation can be cancelled or confirmed without duplicate requests', async () => {
  const user = userEvent.setup();
  const f = mountSideMenu({
    width: 390,
    engine: {
      state: 'running',
      revision: 'rev1',
      ui_revision: 'ui1',
      ui_page: 'page-1',
      restarts: 0,
      last_exit: 0,
      pid: 42,
    },
    children: <main><textarea aria-label="작성" /></main>,
  });
  const field = screen.getByRole('textbox', { name: '작성' }) as HTMLTextAreaElement;
  await user.type(field, '초안 내용');

  const toggle = screen.getByRole('button', { name: '탐색 열기' });
  await user.click(toggle);
  const drawer = await screen.findByRole('dialog', { name: '탐색' }) as HTMLDialogElement;
  expect(drawer.open).toBe(true);
  const trigger = await within(drawer).findByRole('button', { name: /엔진 실행 중/ });
  await user.click(trigger);

  const menu = await screen.findByRole('dialog', { name: '메뉴' });
  await user.click(within(menu).getByRole('button', { name: 'UI 재시작' }));
  expect(drawer.open).toBe(false);
  expect(document.activeElement).toBe(toggle);
  await waitFor(() => expect(f.posts().filter(call => call.path === '/ui/restart')).toHaveLength(1));

  // Server finishes UI restart and SSE reports a new ui_page -> ReloadBoundary opens confirmation above the closed drawer.
  act(() => f.store.rows({
    source: 'A',
    engine: { state: 'running', revision: 'rev1', ui_revision: 'ui2', ui_page: 'page-2', restarts: 1, last_exit: 0, pid: 42 },
  }));
  const firstConfirm = await screen.findByRole('dialog', { name: '새로고침' });
  expect(drawer.open).toBe(false);
  await user.click(within(firstConfirm).getByRole('button', { name: '취소' }));
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '새로고침' })).toBeNull());
  expect(f.reloads()).toBe(0);
  expect(field.value).toBe('초안 내용');
  await waitFor(() => expect(document.activeElement).toBe(toggle));

  // Even if the user reopens the phone drawer before a subsequent ui_page reconnect prompt, the drawer closes before confirmation.
  await user.click(toggle);
  expect(drawer.open).toBe(true);
  const nextBase = base('A', 51);
  nextBase.sources[0].snapshot = {
    ...nextBase.sources[0].snapshot,
    engine: { state: 'running', revision: 'rev1', ui_revision: 'ui3', ui_page: 'page-3', restarts: 2, last_exit: 0, pid: 42 },
    providers: [{ id: 'codex', name: 'Codex' }],
  };
  act(() => f.store.base(nextBase));
  const secondConfirm = await screen.findByRole('dialog', { name: '새로고침' });
  expect(drawer.open).toBe(false);
  await user.click(within(secondConfirm).getByRole('button', { name: '새로고침' }));
  await waitFor(() => expect(f.reloads()).toBe(1));
  expect(f.posts().filter(call => call.path === '/ui/restart')).toHaveLength(1);
});
