import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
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
const providers = [
  { id: 'codex', name: 'Codex' }, { id: 'claude', name: 'Claude' }, { id: 'gemini', name: 'Gemini' },
  { id: 'coral', name: 'Coral' }, { id: 'hive', name: 'Hive' },
];

async function resizeTo(width: number) {
  await act(async () => {
    window.innerWidth = width;
    window.dispatchEvent(new Event('resize'));
  });
}

function account(provider: string, rank: number, extra: Record<string, unknown> = {}) {
  return { key: `${provider}-${rank}`, rank, name: `${provider}${rank}@example.invalid`, provider, connected: true, state: 'active', observed_at: '2026-01-01T00:00:00Z', ...extra };
}

function defaultQuotas() {
  const window = (label: string, used: number) => ({ label, used_percent: used, resets_at: '2099-01-01T00:00:00Z' });
  return [
    account('codex', 1, { windows: [window('5h', 37), window('1w', 12)] }),
    account('codex', 2, { state: 'exhausted', windows: [window('5h', 99)] }),
    account('claude', 1, { windows: [window('5h', 64)] }),
    account('gemini', 1, { windows: [] }),
    account('coral', 1, { kind: 'api_key', credits: '$34.14' }),
    account('hive', 1, { windows: [window('1w', 8)] }),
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
      projects: [
        { name: 'Alpha', status: 'running', observation: { background: [{ stage: 'wiki', run: 7 }] } },
        { name: 'Beta', status: 'failed', reason: 'locked by another engine' },
      ],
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
  initial.sources[0].snapshot = { ...initial.sources[0].snapshot, engine, providers };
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

const nav = () => screen.getByRole('navigation', { name: '탐색' });
const trigger = (scope: HTMLElement = nav()) => within(scope).getByRole('button', { name: /^(?:엔진|상태 확인 불가|켜는 중|끄는 중)/ });
const menuOf = (opener: HTMLElement) => document.getElementById(opener.getAttribute('aria-controls') ?? '') as HTMLElement;
async function openMenu(user: ReturnType<typeof userEvent.setup>, opener = trigger()) {
  await user.click(opener);
  await waitFor(() => expect(opener.getAttribute('aria-expanded')).toBe('true'));
  return menuOf(opener);
}
// happy-dom has no hit testing, so Astryx's press model cannot find the row under a released pointer.
// Rows are activated the way the keyboard does it: a synthesized click.
const press = (row: HTMLElement) => act(() => { fireEvent.click(row); });
async function openSub(menu: HTMLElement, name: RegExp) {
  const row = within(menu).getByRole('menuitem', { name });
  press(row);
  await waitFor(() => expect(row.getAttribute('aria-expanded')).toBe('true'));
  return document.getElementById(row.getAttribute('aria-controls') ?? '') as HTMLElement;
}
/** 엔진 줄은 맨 아래 하위 메뉴다. 끄기·켜기, UI 재시작, 자세히는 그 안에 있다. */
const engineRow = (menu: HTMLElement) =>
  [...menu.querySelectorAll<HTMLElement>('[role="menuitem"][aria-haspopup="menu"]')].at(-1)!;
async function openEngine(menu: HTMLElement) {
  const row = engineRow(menu);
  press(row);
  await waitFor(() => expect(row.getAttribute('aria-expanded')).toBe('true'));
  return document.getElementById(row.getAttribute('aria-controls') ?? '') as HTMLElement;
}
const menuClosed = (opener: HTMLElement) => waitFor(() => expect(opener.getAttribute('aria-expanded')).toBe('false'));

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
  vi.restoreAllMocks();
  localStorage.clear();
  window.history.replaceState(null, '', '/');
  await resizeTo(initialWidth);
});

it('shows the tightest provider without an account name and lists one row per provider, refreshing limits once on open', async () => {
  const user = userEvent.setup();
  const f = mountSideMenu();

  // ① Closed row: engine state and the provider whose limit is tightest, never an account name.
  const opener = await within(nav()).findByRole('button', { name: '엔진 실행 중 · Claude 64%' });
  expect(opener.textContent).not.toContain('@example.invalid');
  expect(opener.getAttribute('data-layout-focus')).toBe('side-menu');
  expect(f.calls.filter(call => call.path === '/api/quotas')).toHaveLength(1);
  expect(f.calls.filter(call => call.path === '/quota/refresh')).toHaveLength(0);

  // ⑤ Opening starts one limit refresh and no extra quota read.
  const menu = await openMenu(user, opener);
  await waitFor(() => expect(f.calls.filter(call => call.path === '/quota/refresh')).toHaveLength(1));
  expect(f.calls.filter(call => call.path === '/api/quotas')).toHaveLength(1);

  // ④ One row per connected provider (active account, else the first), then 사용량 자세히 → /usage.
  const usage = within(menu).getByRole('group', { name: '사용현황' });
  const rows = within(usage).getAllByRole('menuitem').map(row => row.textContent);
  expect(rows).toHaveLength(7);
  expect(rows[0]).toMatch(/^Codex · 5h37% · /);
  expect(rows[1]).toMatch(/^Claude · 5h64% · /);
  expect(rows[2]).toBe('Gemini한도 정보 없음');
  expect(rows[3]).toBe('Coral · 잔액$34.14');
  expect(rows[4]).toMatch(/^Hive · 1w8% · /);
  expect(rows[5]).toBe('조회 중…');
  expect(menu.textContent).not.toContain('@example.invalid');
  for (const label of ['프로젝트', '비교', '설정']) {
    expect(within(menu).getByRole('menuitem', { name: label })).toBeTruthy();
  }
  expect(within(menu).getByRole('menuitem', { name: '프로젝트' }).getAttribute('href')).toBe('/projects');
  expect(within(menu).getByRole('menuitem', { name: /^테마(?! 수정)/ }).getAttribute('aria-haspopup')).toBe('menu');
  expect(within(menu).getByRole('menuitem', { name: /^크기/ }).textContent).toBe('크기촘촘');
  expect(within(menu).getByRole('menuitem', { name: /^언어/ }).textContent).toBe('언어한국어');
  expect(engineRow(menu).textContent).toMatch(/^엔진 실행 중/);
  const engineItems = await openEngine(menu);
  expect(within(engineItems).getAllByRole('menuitem').map(row => row.textContent)).toEqual(['엔진 끄기', 'UI 재시작', '엔진 자세히']);

  const details = within(usage).getByRole('menuitem', { name: '사용량 자세히' });
  expect(details.getAttribute('href')).toBe('/usage');
  press(details);
  expect(location.pathname).toBe('/usage');
  await menuClosed(opener);
});

it('confirms engine stop once, shows the details window, and explains blocked UI restart while engine start is pending', async () => {
  const user = userEvent.setup();
  const startReply = deferred<Response>();
  const f = mountSideMenu({
    fetcher: async path => (path === '/engine/start' ? startReply.promise : Response.json({})),
  });
  const toasts = () => screen.getByRole('region', { name: '알림' });

  // ③ 엔진 자세히 opens a small window with the pid line and the project the engine could not take.
  press(within(await openEngine(await openMenu(user))).getByRole('menuitem', { name: '엔진 자세히' }));
  const details = await screen.findByRole('dialog', { name: '엔진 자세히' });
  expect(details.textContent).toContain('pid 42');
  expect(details.textContent).toContain('Beta · 맡지 못함 · locked by another engine');
  await user.keyboard('{Escape}');
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '엔진 자세히' })).toBeNull());

  // ② Engine stop requires confirmation and posts /engine/stop once.
  press(within(await openEngine(await openMenu(user))).getByRole('menuitem', { name: '엔진 끄기' }));
  expect(f.posts().filter(call => call.path === '/engine/stop')).toHaveLength(0);
  const confirmDialog = await screen.findByRole('dialog', { name: '엔진 끄기' });
  await user.click(within(confirmDialog).getByRole('button', { name: '엔진 끄기' }));
  await waitFor(() => expect(f.posts().filter(call => call.path === '/engine/stop')).toHaveLength(1));

  act(() => f.store.rows({ source: 'A', engine: { state: 'stopped' } }));
  await waitFor(() => expect(trigger().textContent).toContain('엔진 꺼짐'));
  const stoppedMenu = await openEngine(await openMenu(user));
  const start = within(stoppedMenu).getByRole('menuitem', { name: /^엔진 켜기/ });
  expect(start.textContent).toContain('엔진을 켜면 Task 선택과 자동시작이 초기화되어 아무 Task도 실행하지 않습니다.');
  press(start);
  expect(f.posts().map(call => call.path)).toEqual(['/quota/refresh', '/engine/stop', '/engine/start']);
  expect(trigger().textContent).toContain('켜는 중…');

  const whileStarting = await openEngine(await openMenu(user));
  expect(within(whileStarting).getByRole('menuitem', { name: /^켜는 중…/ }).getAttribute('aria-disabled')).toBe('true');
  press(within(whileStarting).getByRole('menuitem', { name: 'UI 재시작' }));
  expect(f.posts().filter(call => call.path === '/ui/restart')).toHaveLength(0);
  expect(within(toasts()).getByRole('alert').textContent).toContain('엔진 켜기 진행 중에는 UI 재시작 동작을 실행할 수 없습니다.');

  await act(async () => startReply.resolve(Response.json({})));
  act(() => f.store.rows({ source: 'A', engine: { state: 'running' } }));
  expect(trigger().textContent).toContain('엔진 실행 중');
});

it('shows 상태 확인 불가 as a disabled engine row when the engine cannot be read', async () => {
  const user = userEvent.setup();
  mountSideMenu({ engine: { error: 'engine unreachable' } });
  const top = await openMenu(user, await within(nav()).findByRole('button', { name: /^상태 확인 불가/ }));
  expect(engineRow(top).textContent).toBe('상태 확인 불가');
  const menu = await openEngine(top);
  expect(within(menu).getByRole('menuitem', { name: '상태 확인 불가' }).getAttribute('aria-disabled')).toBe('true');
  expect(within(menu).queryByRole('menuitem', { name: '엔진 끄기' })).toBeNull();
});

it('confirms language change while editing, preserves draft on Escape, and sends one request on confirm', async () => {
  const user = userEvent.setup();
  const response = deferred<Response>();
  const f = mountSideMenu({
    fetcher: async path => (path === '/settings/language' ? response.promise : Response.json({})),
    children: <main><textarea aria-label="작성" /></main>,
  });
  const field = screen.getByRole('textbox', { name: '작성' }) as HTMLTextAreaElement;
  await user.type(field, '남길 글');
  field.setSelectionRange(1, 3, 'backward');

  const pickEnglish = async () => {
    const languages = await openSub(await openMenu(user), /^언어/);
    expect(within(languages).getAllByRole('menuitemradio')).toHaveLength(5);
    expect(within(languages).getByRole('menuitemradio', { name: '한국어' }).getAttribute('aria-checked')).toBe('true');
    press(within(languages).getByRole('menuitemradio', { name: 'English' }));
  };

  // ⑥ Dirty edit requires confirmation; Escape cancels without POST and keeps draft + selection.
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

it('previews a focused theme, restores it when the sub-menu closes unpicked, and picks with one click', async () => {
  const user = userEvent.setup();
  mountSideMenu();
  const opener = trigger();

  const themes = await openSub(await openMenu(user, opener), /^테마(?! 수정)/);
  expect(within(themes).getByRole('menuitem', { name: '테마 수정' }).getAttribute('href')).toBe('/settings/theme');
  act(() => within(themes).getByRole('menuitemradio', { name: '기본 다크' }).focus());
  expect(document.documentElement.dataset.palette).toBe('dark');
  await user.keyboard('{Escape}');
  expect(document.documentElement.dataset.palette).toBe('light');
  await user.keyboard('{Escape}');
  await menuClosed(opener);
  expect(document.documentElement.dataset.palette).toBe('light');

  const again = await openSub(await openMenu(user, opener), /^테마(?! 수정)/);
  press(within(again).getByRole('menuitemradio', { name: '기본 다크' }));
  await menuClosed(opener);
  expect(document.documentElement.dataset).toMatchObject({ palette: 'dark', scheme: 'dark' });
  expect(localStorage.getItem('theme')).toBe('dark');
});

it('keeps the menu open after a theme is picked by touch, so another can be tried', async () => {
  const originalMedia = window.matchMedia;
  window.matchMedia = query => {
    const media = originalMedia.call(window, query);
    if (query.includes('pointer: coarse')) Object.defineProperty(media, 'matches', { value: true });
    return media;
  };
  try {
    const user = userEvent.setup();
    mountSideMenu();
    const opener = trigger();
    const themes = await openSub(await openMenu(user, opener), /^테마(?! 수정)/);
    press(within(themes).getByRole('menuitemradio', { name: '기본 다크' }));
    expect(localStorage.getItem('theme')).toBe('dark');
    expect(opener.getAttribute('aria-expanded')).toBe('true');
    press(within(themes).getByRole('menuitemradio', { name: '기본 라이트' }));
    expect(localStorage.getItem('theme')).toBe('light');
    expect(opener.getAttribute('aria-expanded')).toBe('true');
    await user.keyboard('{Escape}{Escape}');
    await menuClosed(opener);
    expect(document.documentElement.dataset.palette).toBe('light');
  } finally { window.matchMedia = originalMedia; }
});

it('stores the chosen text size on <html>, and keeps it for this page only when storage refuses', async () => {
  const user = userEvent.setup();
  mountSideMenu();
  const opener = trigger();
  expect(document.documentElement.hasAttribute('data-text-size')).toBe(false);

  const sizes = await openSub(await openMenu(user, opener), /^크기/);
  expect(within(sizes).getByRole('menuitemradio', { name: '촘촘' }).getAttribute('aria-checked')).toBe('true');
  press(within(sizes).getByRole('menuitemradio', { name: '넉넉' }));
  await menuClosed(opener);
  expect(document.documentElement.dataset.textSize).toBe('roomy');
  expect(localStorage.getItem('shell:text-size')).toBe('roomy');

  const denied = vi.spyOn(window.localStorage, 'setItem').mockImplementation(() => { throw new Error('denied'); });
  const blocked = await openSub(await openMenu(user, opener), /^크기/);
  press(within(blocked).getByRole('menuitemradio', { name: '촘촘' }));
  expect(document.documentElement.hasAttribute('data-text-size')).toBe(false);
  expect(localStorage.getItem('shell:text-size')).toBe('roomy');

  denied.mockRestore();
  const restored = await openSub(await openMenu(user, opener), /^크기/);
  expect(within(restored).getByRole('menuitemradio', { name: '촘촘' }).getAttribute('aria-checked')).toBe('true');
  press(within(restored).getByRole('menuitemradio', { name: '넉넉' }));
  expect(localStorage.getItem('shell:text-size')).toBe('roomy');
  expect(document.documentElement.dataset.textSize).toBe('roomy');
});

it('opens the same menu from the collapsed sidebar icon and returns focus to the trigger on Escape', async () => {
  const user = userEvent.setup();
  mountSideMenu();

  await user.click(within(nav()).getByRole('button', { name: '사이드바 접기' }));
  const collapsed = await within(nav()).findByRole('button', { name: '엔진 실행 중 · Claude 64%' });

  // ⑦ Open from the collapsed rail, then Escape returns focus to the trigger.
  const menu = await openMenu(user, collapsed);
  expect(within(menu).getByRole('menuitem', { name: '사용량 자세히' })).toBeTruthy();
  expect(engineRow(menu).textContent).toMatch(/^엔진 실행 중/);
  await user.keyboard('{Escape}');
  await menuClosed(collapsed);
  await waitFor(() => expect(document.activeElement).toBe(collapsed));
});

it('keeps the bottom menu reachable inside the phone drawer and closes the drawer cleanly before engine stop confirmation', async () => {
  const user = userEvent.setup();
  const f = mountSideMenu({ width: 390 });
  await user.click(screen.getByRole('button', { name: '탐색 열기' }));
  const drawer = await screen.findByRole('dialog', { name: '탐색' }) as HTMLDialogElement;
  const menu = await openMenu(user, await within(drawer).findByRole('button', { name: '엔진 실행 중 · Claude 64%' }));
  press(within(await openEngine(menu)).getByRole('menuitem', { name: '엔진 끄기' }));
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
  const menu = await openMenu(user, await within(drawer).findByRole('button', { name: /엔진 실행 중/ }));
  press(within(await openEngine(menu)).getByRole('menuitem', { name: 'UI 재시작' }));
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
    providers,
  };
  act(() => f.store.base(nextBase));
  const secondConfirm = await screen.findByRole('dialog', { name: '새로고침' });
  expect(drawer.open).toBe(false);
  await user.click(within(secondConfirm).getByRole('button', { name: '새로고침' }));
  await waitFor(() => expect(f.reloads()).toBe(1));
  expect(f.posts().filter(call => call.path === '/ui/restart')).toHaveLength(1);
});
