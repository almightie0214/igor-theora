import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it, vi } from 'vitest';
import { ThemeEditor } from './ThemeEditor';
import { ThemeList } from './ThemeList';
import { inline, memoryStorage, mountTheme, root } from './test-helpers';
import type { CustomTheme } from './calc/custom';
import type { ThemeRule } from './calc/variables';

const rules: ThemeRule[] = [
  { selector: ':root,[data-palette]', vars: {
    '--mix-hover': '5%', '--mix-active': '9%', '--mix-soft': '16%', '--mix-status-text': '30%',
    '--p-primary-bg': 'var(--accent-fill)', '--p-link-text': 'var(--accent-text)',
    '--p-badge-blocked-bg': 'var(--blocked-bg)', '--p-badge-blocked-text': 'var(--text)',
    '--p-chat-message-bg': 'var(--accent-soft)',
  } },
  { selector: ':root', vars: { '--pending': '#8b8d98', '--ready': '#3b7cf0', '--running': '#0e9bb0' } },
  { selector: '[data-scheme=light]', vars: {
    '--bg': '#ffffff', '--bg-sub': '#f7f7f8', '--line': '#e6e6ea', '--text': '#1c1c1f', '--text-sub': '#62636c',
    '--muted': '#6f717c', '--accent': '#5b5bd6', '--accent-text': '#4848b8', '--accent-fill': '#5b5bd6',
    '--on-accent': '#ffffff', '--blocked': '#e5484d', '--mix-status-bg': '12%', '--mix-status-ink': '25%',
    '--bg-hover': 'color-mix(in srgb, var(--text) var(--mix-hover), transparent)',
    '--accent-soft': 'color-mix(in srgb, var(--accent) var(--mix-soft), transparent)',
    '--blocked-bg': 'color-mix(in srgb, var(--blocked) var(--mix-status-bg), transparent)',
  } },
  { selector: '[data-scheme=dark]', vars: {
    '--bg': '#0f1011', '--text': '#ededef', '--accent': '#7c7cf0', '--accent-text': '#9a9aff',
    '--blocked-bg': 'color-mix(in srgb, var(--blocked) var(--mix-status-bg), transparent)', '--mix-status-bg': '18%',
  } },
  { selector: '[data-palette=light]', vars: { '--bg': '#ffffff', '--text': '#1c1c1f', '--accent': '#5b5bd6' } },
];
const current = { id: 'light', name: '기본 라이트', scheme: 'light' as const };
afterEach(() => { vi.useRealTimers(); root().removeAttribute('style'); root().removeAttribute('data-palette'); root().removeAttribute('data-scheme'); vi.restoreAllMocks(); vi.unstubAllGlobals(); });

async function openPalette(part = '주 버튼', role = '배경') {
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: new RegExp(`^${part}$`) }));
  const roles = await screen.findByRole('dialog', { name: part });
  await user.click(within(roles).getByRole('button', { name: `${part} · ${role}` }));
  return screen.findByRole('dialog', { name: '색 팔레트' });
}
const editor = (rules_: ThemeRule[] = rules) => mountTheme(<ThemeEditor current={current} rules={rules_} />);
// A pick starts outside the palette: the sample part is reachable by keyboard, then its role.
async function pickSource(part: string, role: string) {
  const user = userEvent.setup();
  const node = screen.getByRole('button', { name: new RegExp(`^${part}$`) });
  node.focus();
  expect(node).toBe(document.activeElement);
  await user.keyboard('{Enter}');
  const menu = await screen.findByRole('dialog', { name: new RegExp(part) });
  await user.click(within(menu).getByRole('button', { name: `${part} · ${role}` }));
}

it('stores the chosen theme and previews cards without writing', async () => {
  const user = userEvent.setup(), storage = memoryStorage({ theme: 'light' });
  mountTheme(<ThemeList />, storage);
  const darkCard = screen.getByRole('button', { name: '기본 다크' });
  expect(darkCard.dataset).toMatchObject({ palette: 'dark', scheme: 'dark' });
  expect(darkCard.hasAttribute('data-theme')).toBe(false);
  await user.hover(darkCard);
  expect(root().dataset.scheme).toBe('dark');
  expect(storage.writes).toEqual([]);
  await user.unhover(darkCard);
  expect(root().dataset.scheme).toBe('light');
  await user.click(darkCard);
  expect(storage.data.get('theme')).toBe('dark');
  expect(root().dataset).toMatchObject({ palette: 'dark', scheme: 'dark' });
  expect(storage.data.has('customThemes')).toBe(false);
});

it('edits a part color directly and returns it to automatic without persisting', async () => {
  const user = userEvent.setup(), storage = memoryStorage({ theme: 'light' });
  mountTheme(<ThemeEditor current={current} rules={rules} />, storage);
  const palette = await openPalette();
  await user.click(within(palette).getByRole('button', { name: '직접' }));
  const hex = within(palette).getByRole('textbox', { name: '16진수' });
  await user.clear(hex); await user.type(hex, '#123456');
  expect(inline('--p-primary-bg')).toBe('#123456');
  await user.click(within(palette).getByRole('button', { name: '자동' }));
  expect(inline('--p-primary-bg')).toBe('');
  expect([...storage.data.keys()]).toEqual(['theme']);
});

it('offers only the three badge label modes and hides the color fields', async () => {
  const user = userEvent.setup();
  editor();
  const label = await openPalette('막힘 뱃지', '글자');
  for (const name of ['자동', '검정', '흰색']) expect(within(label).getByRole('button', { name })).toBeTruthy();
  expect(within(label).queryByRole('button', { name: '가져오기' })).toBeNull();
  await user.click(within(label).getByRole('button', { name: '검정' }));
  expect(inline('--p-badge-blocked-text')).toBe('#000000');
  expect(within(label).queryByRole('textbox', { name: '16진수' })).toBeNull();
});

it('writes a ratio and switches the status-color scheme', async () => {
  const user = userEvent.setup();
  editor();
  const ratio = screen.getByRole('slider', { name: '상태 바탕 = 상태색을 바탕에 얹는 양' });
  await user.click(ratio); await user.keyboard('{ArrowRight}');
  expect(inline('--mix-status-bg')).toMatch(/%$/);
  await user.click(screen.getByRole('button', { name: '라이트 상태색·그림자 기본값' }));
  await user.click(await screen.findByRole('option', { name: '다크' }));
  expect(root().dataset.scheme).toBe('dark');
});

it('rejects a cycle and leaves the applied map unchanged', async () => {
  const user = userEvent.setup();
  editor();
  const palette = await openPalette('주 버튼', '글자');
  await user.click(within(palette).getByRole('button', { name: '연결' }));
  await pickSource('주 버튼', '배경');
  expect(inline('--p-primary-text')).toBe('var(--p-primary-bg)');
  await user.keyboard('{Escape}');
  const second = await openPalette('주 버튼', '배경');
  await user.click(within(second).getByRole('button', { name: '연결' }));
  await pickSource('주 버튼', '글자');
  expect(await screen.findByText('순환')).toBeTruthy();
  expect(inline('--p-primary-bg')).toBe('');
  expect(inline('--p-primary-text')).toBe('var(--p-primary-bg)');
});

it.each([
  { mode: 'readable', color: 'rgb(0, 0, 0)', expected: '#000000' },
  { mode: 'unreadable', color: 'lab(50 0 0)', expected: 'var(--p-primary-bg)' },
])('imports a $mode sample source with keyboard activation and preserves the link on failure', async ({ mode, color, expected }) => {
  const user = userEvent.setup(), initial = 'var(--p-primary-bg)';
  // happy-dom cannot resolve the probe's computed color; leave other style reads native.
  const descriptor = Object.getOwnPropertyDescriptor(globalThis, 'getComputedStyle')!;
  const real = getComputedStyle;
  Object.defineProperty(globalThis, 'getComputedStyle', { configurable: true, writable: true, enumerable: descriptor.enumerable,
    value: (element: Element, pseudo?: string | null) =>
      (element as HTMLElement).style?.getPropertyValue('color')?.startsWith('var(')
        ? { color } as CSSStyleDeclaration : real(element, pseudo),
  });
  try {
    mountTheme(<ThemeEditor current={{ ...current, vars: { '--p-link-text': initial } }} rules={rules} />);
    expect(inline('--p-link-text')).toBe(initial);
    const palette = await openPalette('링크', '글자');
    await user.click(within(palette).getByRole('button', { name: '가져오기' }));
    // Picking closes the palette without disabling the source sample.
    expect(screen.queryByRole('dialog', { name: '색 팔레트' })).toBeNull();
    expect(screen.getByRole('button', { name: '주 버튼' }).hasAttribute('disabled')).toBe(false);
    await pickSource('주 버튼', '배경');
    if (mode === 'unreadable') expect(await screen.findByText('색을 읽을 수 없습니다')).toBeTruthy();
    expect(inline('--p-link-text')).toBe(expected);
  } finally { Object.defineProperty(globalThis, 'getComputedStyle', descriptor); }
});

it('links a direct color to another sample source and reports its followers', async () => {
  const user = userEvent.setup();
  mountTheme(<ThemeEditor current={{ ...current, vars: { '--p-link-text': '#000000' } }} rules={rules} />);
  expect(inline('--p-link-text')).toBe('#000000');
  const palette = await openPalette('링크', '글자');
  await user.click(within(palette).getByRole('button', { name: '연결' }));
  await pickSource('주 버튼', '배경');
  expect(inline('--p-link-text')).toBe('var(--p-primary-bg)');
  const target = await openPalette('주 버튼', '배경');
  expect(within(target).getByText(/^같이 바뀜 · 링크 글자$/)).toBeTruthy();
  await user.keyboard('{Escape}');
});

it('keeps the source-pick map intact on Escape and on an outside press', async () => {
  const user = userEvent.setup();
  editor();
  const applied = () => document.documentElement.getAttribute('style');
  for (const dismiss of ['Escape', 'outside'] as const) {
    const palette = await openPalette('링크', '글자');
    await user.click(within(palette).getByRole('button', { name: '연결' }));
    const before = applied();
    if (dismiss === 'Escape') await user.keyboard('{Escape}');
    else await user.click(screen.getByRole('textbox', { name: '이름' }));
    expect(applied()).toBe(before);
    expect(screen.queryByRole('dialog', { name: /연결할 색/ })).toBeNull();
    // The mode ended: the next part opens its roles again instead of a source menu.
    await user.click(screen.getByRole('button', { name: /^본문$/ }));
    expect(await screen.findByRole('dialog', { name: '본문' })).toBeTruthy();
    await user.keyboard('{Escape}');
  }
});

it('saves once under the same id and deletes the custom theme after one confirmation', async () => {
  const user = userEvent.setup(), storage = memoryStorage();
  const first = mountTheme(<ThemeEditor current={current} rules={rules} />, storage);
  await user.clear(screen.getByRole('textbox', { name: '이름' }));
  await user.type(screen.getByRole('textbox', { name: '이름' }), '내 테마');
  await user.click(screen.getByRole('button', { name: '저장' }));
  const saved = JSON.parse(storage.data.get('customThemes')!);
  expect(saved).toHaveLength(1);
  expect(saved[0]).toMatchObject({ name: '내 테마', base: 'light', scheme: 'light' });
  expect(storage.data.get('theme')).toBe(saved[0].id);
  first.unmount();
  mountTheme(<ThemeEditor current={saved[0]} rules={rules} />, storage);
  expect(screen.queryByRole('button', { name: '저장' })).toBeNull();
  expect(screen.queryByRole('button', { name: '취소' })).toBeNull();
  const nameField = screen.getByRole('textbox', { name: '이름' });
  await user.type(nameField, '!{Enter}');
  const updated = JSON.parse(storage.data.get('customThemes')!) as CustomTheme[];
  expect(updated).toHaveLength(1);
  expect(updated[0].name).toBe('내 테마!');
  await user.click(screen.getByRole('button', { name: '삭제' }));
  expect(screen.getByRole('dialog', { name: '정말 삭제' })).toBeTruthy();
  expect(JSON.parse(storage.data.get('customThemes')!)).toHaveLength(1);
  await user.click(within(screen.getByRole('dialog', { name: '정말 삭제' })).getByRole('button', { name: '삭제' }));
  await waitFor(() => expect(storage.data.get('customThemes')).toBe('[]'));
  expect(storage.data.get('theme')).toBe('light');
  expect(root().dataset).toMatchObject({ palette: 'light', scheme: 'light' });
});

it('reports a failed save without losing the edited values', async () => {
  const user = userEvent.setup(), storage = memoryStorage();
  storage.setItem = () => { throw new Error('quota exceeded'); };
  mountTheme(<ThemeEditor current={current} rules={rules} />, storage);
  const palette = await openPalette();
  await user.click(within(palette).getByRole('button', { name: '직접' }));
  await user.click(within(palette).getByRole('button', { name: /^색 1$/ }));
  const picked = inline('--p-primary-bg');
  expect(picked).toMatch(/^#/);
  await user.keyboard('{Escape}');
  await user.click(screen.getByRole('button', { name: '저장' }));
  expect((await screen.findByRole('alert')).textContent).toContain('quota exceeded');
  expect(inline('--p-primary-bg')).toBe(picked);
});

it('copies the current base declarations as a CSS block', async () => {
  const user = userEvent.setup(), writes: string[] = [];
  vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText: async (text: string) => { writes.push(text); } } });
  editor();
  await user.click(screen.getByRole('button', { name: 'CSS로 복사' }));
  await waitFor(() => expect(writes).toHaveLength(1));
  expect(writes[0]).toMatch(/^\[data-palette=나의-테마\]\{.*--accent:#5b5bd6;.*color-scheme:light;\}$/);
  expect(await screen.findByText('복사됨')).toBeTruthy();
});

it('restores an unfinished edit when a saved-theme preview ends', async () => {
  const user = userEvent.setup(), storage = memoryStorage();
  mountTheme(<><ThemeList /><ThemeEditor current={current} rules={rules} /></>, storage);
  const palette = await openPalette();
  await user.click(within(palette).getByRole('button', { name: '직접' }));
  const hex = within(palette).getByRole('textbox', { name: '16진수' });
  await user.clear(hex); await user.type(hex, '#654321');
  expect(inline('--p-primary-bg')).toBe('#654321');
  await user.click(document.body);
  await act(async () => { await user.hover(screen.getByRole('button', { name: '기본 다크' })); });
  expect(root().dataset.palette).toBe('dark');
  await act(async () => { await user.unhover(screen.getByRole('button', { name: '기본 다크' })); });
  expect(root().dataset.palette).toBe('light');
  expect(inline('--p-primary-bg')).toBe('#654321');
});

function savedCustomStorage(theme: CustomTheme) {
  return memoryStorage({ theme: theme.id, customThemes: JSON.stringify([theme]) });
}

it('saves typed edits on a custom theme only on blur or non-IME Enter and persists across reopen', async () => {
  const user = userEvent.setup();
  const initial: CustomTheme = { id: 'custom-1', name: '기존 테마', base: 'light', scheme: 'light', vars: { '--p-primary-bg': '#123456' } };
  const storage = savedCustomStorage(initial);
  const first = mountTheme(<ThemeEditor current={initial} rules={rules} />, storage);

  const nameInput = screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement;
  vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout'] });
  fireEvent.focus(nameInput);
  fireEvent.change(nameInput, { target: { value: '바뀐 테마' } });
  act(() => { vi.advanceTimersByTime(1500); });
  expect(storage.writes).toEqual([]);
  fireEvent.compositionStart(nameInput);
  fireEvent.keyDown(nameInput, { key: 'Enter' });
  fireEvent.compositionEnd(nameInput);
  expect(storage.writes).toEqual([]);
  fireEvent.keyDown(nameInput, { key: 'Enter' });
  expect(storage.writes).toEqual(['customThemes']);
  fireEvent.blur(nameInput);
  expect(storage.writes).toEqual(['customThemes']);
  vi.useRealTimers();

  const palette = await openPalette();
  const hexInput = within(palette).getByRole('textbox', { name: '16진수' }) as HTMLInputElement;
  vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout'] });
  fireEvent.focus(hexInput);
  fireEvent.change(hexInput, { target: { value: '#654321' } });
  act(() => { vi.advanceTimersByTime(1500); });
  expect(storage.writes).toEqual(['customThemes']);
  fireEvent.compositionStart(hexInput);
  fireEvent.keyDown(hexInput, { key: 'Enter' });
  fireEvent.compositionEnd(hexInput);
  expect(storage.writes).toEqual(['customThemes']);
  fireEvent.blur(hexInput);
  expect(storage.writes).toEqual(['customThemes', 'customThemes']);
  vi.useRealTimers();

  const hueInput = within(palette).getByRole('textbox', { name: '색상 값' }) as HTMLInputElement;
  vi.useFakeTimers({ toFake: ['Date', 'setTimeout', 'clearTimeout'] });
  fireEvent.focus(hueInput);
  fireEvent.change(hueInput, { target: { value: '120' } });
  act(() => { vi.advanceTimersByTime(1500); });
  expect(storage.writes).toEqual(['customThemes', 'customThemes']);
  fireEvent.keyDown(hueInput, { key: 'Enter' });
  expect(storage.writes).toEqual(['customThemes', 'customThemes', 'customThemes']);
  fireEvent.blur(hueInput);
  expect(storage.writes).toEqual(['customThemes', 'customThemes', 'customThemes']);
  vi.useRealTimers();
  first.unmount();

  const stored = JSON.parse(storage.data.get('customThemes')!) as CustomTheme[];
  expect(stored).toHaveLength(1);
  expect(stored[0].name).toBe('바뀐 테마');
  expect(stored[0].vars['--p-primary-bg']).not.toBe('#654321');
  mountTheme(<ThemeEditor current={stored[0]} rules={rules} />, storage);
  expect((screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement).value).toBe('바뀐 테마');
  expect(inline('--p-primary-bg')).toBe(stored[0].vars['--p-primary-bg']);
  await user.click(screen.getByRole('button', { name: /^주 버튼$/ }));
  const reopenedRoles = await screen.findByRole('dialog', { name: '주 버튼' });
  await user.click(within(reopenedRoles).getByRole('button', { name: '주 버튼 · 배경' }));
  expect((await screen.findByRole('textbox', { name: '16진수' }) as HTMLInputElement).value).toBe(stored[0].vars['--p-primary-bg']);
});

it('saves chosen values and completed drags on a custom theme without a save button', async () => {
  const user = userEvent.setup();
  const initial: CustomTheme = { id: 'custom-2', name: '고르기 테마', base: 'light', scheme: 'light', vars: { '--p-primary-bg': '#123456' } };
  const storage = savedCustomStorage(initial);
  mountTheme(<ThemeEditor current={initial} rules={rules} />, storage);
  expect(screen.queryByRole('button', { name: '저장' })).toBeNull();

  await user.click(screen.getByRole('button', { name: '라이트 상태색·그림자 기본값' }));
  await user.click(await screen.findByRole('option', { name: '다크' }));
  expect(storage.writes).toHaveLength(1);
  expect((JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0].scheme).toBe('dark');

  const ratio = screen.getByRole('slider', { name: '상태 바탕 = 상태색을 바탕에 얹는 양' });
  await user.click(ratio);
  await user.keyboard('{ArrowRight}');
  expect(storage.writes).toHaveLength(2);
  expect((JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0].vars['--mix-status-bg']).toMatch(/%$/);

  const palette = await openPalette();
  await user.click(within(palette).getByRole('button', { name: /^색 1$/ }));
  expect(storage.writes).toHaveLength(3);
  const pickedColor = (JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0].vars['--p-primary-bg'];
  expect(pickedColor).toMatch(/^#[\da-f]{6}$/i);

  const area = palette.querySelector('.theme-color-area') as HTMLDivElement;
  area.getBoundingClientRect = () => ({ left: 0, top: 0, width: 100, height: 100, right: 100, bottom: 100, x: 0, y: 0, toJSON: () => ({}) });
  area.setPointerCapture = () => {};
  fireEvent.pointerDown(area, { button: 0, pointerId: 1, clientX: 50, clientY: 50 });
  fireEvent.pointerMove(area, { button: 0, pointerId: 1, clientX: 80, clientY: 20 });
  expect(storage.writes).toHaveLength(3);
  fireEvent.pointerUp(area, { button: 0, pointerId: 1, clientX: 80, clientY: 20 });
  expect(storage.writes).toHaveLength(4);
  expect((JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0].vars['--p-primary-bg']).not.toBe(pickedColor);

  await user.click(within(palette).getByRole('button', { name: '자동' }));
  expect(storage.writes).toHaveLength(5);
  expect((JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0].vars['--p-primary-bg']).toBeUndefined();
});

it('keeps built-in theme edits as drafts until Save creates one custom theme', async () => {
  const user = userEvent.setup(), storage = memoryStorage({ theme: 'light' });
  mountTheme(<ThemeEditor current={current} rules={rules} />, storage);
  const nameInput = screen.getByRole('textbox', { name: '이름' });
  await user.clear(nameInput);
  await user.type(nameInput, '새 사용자 테마{Enter}');
  fireEvent.blur(nameInput);
  await user.click(screen.getByRole('button', { name: '라이트 상태색·그림자 기본값' }));
  await user.click(await screen.findByRole('option', { name: '다크' }));
  const ratio = screen.getByRole('slider', { name: '상태 바탕 = 상태색을 바탕에 얹는 양' });
  await user.click(ratio);
  await user.keyboard('{ArrowRight}');
  expect(storage.data.has('customThemes')).toBe(false);
  expect(storage.writes).toEqual([]);

  await user.click(screen.getByRole('button', { name: '저장' }));
  const saved = JSON.parse(storage.data.get('customThemes')!) as CustomTheme[];
  expect(saved).toHaveLength(1);
  expect(saved[0]).toMatchObject({ name: '새 사용자 테마', base: 'light', scheme: 'dark' });
});

it('does not save invalid hex or numeric values on real focus move and keeps text, error, and reload guard across close/reopen', async () => {
  const user = userEvent.setup();
  let reloads = 0;
  const initial: CustomTheme = { id: 'custom-3', name: '검증 테마', base: 'light', scheme: 'light', vars: { '--p-primary-bg': '#123456' } };
  const storage = savedCustomStorage(initial);
  const view = mountTheme(<ThemeEditor current={initial} rules={rules} />, storage, () => { reloads++; });
  const pushPage = (page: string) => act(() => {
    view.store.base({ sources: [{ project: 'A', current: true, after: 1, snapshot: { project: { id: 'A', name: 'A' }, engine: { ui_revision: page, ui_page: page, ui_style: 's1' } } }] });
  });
  pushPage('page-1');
  const palette = await openPalette();

  const hexInput = within(palette).getByRole('textbox', { name: '16진수' }) as HTMLInputElement;
  const nameInput = screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement;
  await user.clear(hexInput);
  await user.type(hexInput, '#123');
  await user.click(nameInput);
  expect(document.activeElement).toBe(nameInput);
  expect(storage.writes).toEqual([]);
  expect(hexInput.isConnected).toBe(true);
  expect(hexInput.value).toBe('#123');
  expect(hexInput.getAttribute('aria-invalid')).toBe('true');

  const hueInput = within(palette).getByRole('textbox', { name: '색상 값' }) as HTMLInputElement;
  await user.clear(hueInput);
  await user.type(hueInput, '999');
  await user.click(nameInput);
  expect(document.activeElement).toBe(nameInput);
  expect(storage.writes).toEqual([]);
  expect(hueInput.isConnected).toBe(true);
  expect(hueInput.value).toBe('999');
  expect(hueInput.getAttribute('aria-invalid')).toBe('true');

  // Closing with Back or Escape still retains drafts, errors, and ReloadBoundary protection.
  await user.click(within(palette).getByRole('button', { name: '뒤로' }));
  expect(screen.queryByRole('dialog', { name: '색 팔레트' })).toBeNull();
  pushPage('page-2');
  const confirm = await screen.findByRole('dialog', { name: '새로고침' });
  expect(reloads).toBe(0);
  await user.click(within(confirm).getByRole('button', { name: '취소' }));
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '새로고침' })).toBeNull());

  const roles = await screen.findByRole('dialog', { name: '주 버튼' });
  await user.click(within(roles).getByRole('button', { name: '주 버튼 · 배경' }));
  const reopened = await screen.findByRole('dialog', { name: '색 팔레트' });
  expect((within(reopened).getByRole('textbox', { name: '16진수' }) as HTMLInputElement).value).toBe('#123');
  expect(within(reopened).getByRole('textbox', { name: '16진수' }).getAttribute('aria-invalid')).toBe('true');
  expect((within(reopened).getByRole('textbox', { name: '색상 값' }) as HTMLInputElement).value).toBe('999');
  expect(within(reopened).getByRole('textbox', { name: '색상 값' }).getAttribute('aria-invalid')).toBe('true');
  expect((JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0].vars['--p-primary-bg']).toBe('#123456');
});

it('reverts a custom theme to the saved values on save failure and retries on request', async () => {
  const user = userEvent.setup();
  const initial: CustomTheme = { id: 'custom-4', name: '원래 이름', base: 'light', scheme: 'light', vars: { '--p-primary-bg': '#123456' } };
  const storage = savedCustomStorage(initial);
  const realSetItem = storage.setItem.bind(storage);
  let fail = true;
  storage.setItem = (key, value) => {
    if (fail) throw new Error('quota exceeded');
    realSetItem(key, value);
  };
  mountTheme(<ThemeEditor current={initial} rules={rules} />, storage);

  await user.click(screen.getByRole('button', { name: '라이트 상태색·그림자 기본값' }));
  await user.click(await screen.findByRole('option', { name: '다크' }));
  expect(root().dataset.scheme).toBe('light');
  expect((await screen.findByRole('alert')).textContent).toContain('quota exceeded');
  fail = false;
  await user.click(screen.getByRole('button', { name: '다시 시도' }));
  expect(screen.queryByRole('alert')).toBeNull();
  expect(root().dataset.scheme).toBe('dark');
  expect((JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0].scheme).toBe('dark');

  fail = true;
  const nameInput = screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement;
  fireEvent.focus(nameInput);
  fireEvent.change(nameInput, { target: { value: '실패 이름' } });
  fireEvent.keyDown(nameInput, { key: 'Enter' });
  expect(nameInput.value).toBe('원래 이름');
  expect((await screen.findByRole('alert')).textContent).toContain('quota exceeded');
  fail = false;
  await user.click(screen.getByRole('button', { name: '다시 시도' }));
  expect(screen.queryByRole('alert')).toBeNull();
  expect(nameInput.value).toBe('실패 이름');
  expect((JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0].name).toBe('실패 이름');

  const palette = await openPalette();
  fail = true;
  const hexInput = within(palette).getByRole('textbox', { name: '16진수' }) as HTMLInputElement;
  fireEvent.focus(hexInput);
  fireEvent.change(hexInput, { target: { value: '#abcdef' } });
  fireEvent.blur(hexInput);
  expect(hexInput.value).toBe('#123456');
  expect(inline('--p-primary-bg')).toBe('#123456');
  expect((await screen.findByRole('alert')).textContent).toContain('quota exceeded');
  fail = false;
  await user.click(screen.getByRole('button', { name: '다시 시도' }));
  expect(screen.queryByRole('alert')).toBeNull();
  expect(hexInput.value).toBe('#abcdef');
  expect(inline('--p-primary-bg')).toBe('#abcdef');
  expect((JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0].vars['--p-primary-bg']).toBe('#abcdef');
});

it('leaves unedited hex blur harmless for translucent colors and sibling invalid drafts', async () => {
  const user = userEvent.setup();
  const translucent = 'color-mix(in srgb, #123456 50%, transparent)';
  const initial: CustomTheme = { id: 'custom-5', name: '반투명 테마', base: 'light', scheme: 'light', vars: { '--p-primary-bg': translucent } };
  const storage = savedCustomStorage(initial);
  mountTheme(<ThemeEditor current={initial} rules={rules} />, storage);
  const first = await openPalette();
  const nameInput = screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement;
  await user.click(within(first).getByRole('textbox', { name: '16진수' }));
  await user.click(nameInput);
  expect(screen.queryByRole('dialog', { name: '색 팔레트' })).toBeNull();
  expect(storage.writes).toEqual([]);
  expect((JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0].vars['--p-primary-bg']).toBe(translucent);

  const palette = await openPalette();
  const valueInput = within(palette).getByRole('textbox', { name: '명도 값' }) as HTMLInputElement;
  await user.clear(valueInput);
  await user.type(valueInput, '999');
  await user.click(within(palette).getByRole('textbox', { name: '16진수' }));
  expect(valueInput.value).toBe('999');
  expect(valueInput.getAttribute('aria-invalid')).toBe('true');

  await user.click(nameInput);
  expect(document.activeElement).toBe(nameInput);
  expect(storage.writes).toEqual([]);
  expect(valueInput.isConnected).toBe(true);
  expect(valueInput.value).toBe('999');
  expect(valueInput.getAttribute('aria-invalid')).toBe('true');
});

it('reverts preview when valid hex becomes invalid and preserves invalid draft across other field saves', async () => {
  const user = userEvent.setup();
  const initial: CustomTheme = { id: 'custom-6', name: '초안 보존', base: 'light', scheme: 'light', vars: { '--p-primary-bg': '#123456' } };
  const storage = savedCustomStorage(initial);
  mountTheme(<ThemeEditor current={initial} rules={rules} />, storage);
  const palette = await openPalette();

  const hexInput = within(palette).getByRole('textbox', { name: '16진수' }) as HTMLInputElement;
  await user.clear(hexInput);
  await user.type(hexInput, '#654321');
  expect(inline('--p-primary-bg')).toBe('#654321');
  await user.keyboard('{Backspace}');
  expect(inline('--p-primary-bg')).toBe('#123456');
  expect(storage.writes).toEqual([]);

  const nameInput = screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement;
  await user.clear(nameInput);
  await user.type(nameInput, '이름만 저장{Enter}');
  expect(hexInput.isConnected).toBe(true);
  expect(hexInput.value).toBe('#65432');
  expect(hexInput.getAttribute('aria-invalid')).toBe('true');
  expect((JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0]).toMatchObject({ name: '이름만 저장', vars: { '--p-primary-bg': '#123456' } });

  await user.click(screen.getByRole('button', { name: '라이트 상태색·그림자 기본값' }));
  await user.click(await screen.findByRole('option', { name: '다크' }));
  expect(hexInput.isConnected).toBe(true);
  expect(hexInput.value).toBe('#65432');
  expect(hexInput.getAttribute('aria-invalid')).toBe('true');
});

it('commits the finalized value when blur, change, and compositionEnd arrive in one turn', async () => {
  const initial: CustomTheme = { id: 'custom-7', name: '조합 테마', base: 'light', scheme: 'light', vars: { '--p-primary-bg': '#123456' } };
  const storage = savedCustomStorage(initial);
  mountTheme(<ThemeEditor current={initial} rules={rules} />, storage);
  const palette = await openPalette();

  const hexInput = within(palette).getByRole('textbox', { name: '16진수' }) as HTMLInputElement;
  act(() => {
    fireEvent.focus(hexInput);
    fireEvent.compositionStart(hexInput);
    fireEvent.change(hexInput, { target: { value: '#123' } });
    fireEvent.blur(hexInput);
    fireEvent.change(hexInput, { target: { value: '#654321' } });
    fireEvent.compositionEnd(hexInput);
  });
  expect((JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0].vars['--p-primary-bg']).toBe('#654321');

  const hueInput = within(palette).getByRole('textbox', { name: '색상 값' }) as HTMLInputElement;
  act(() => {
    fireEvent.focus(hueInput);
    fireEvent.compositionStart(hueInput);
    fireEvent.change(hueInput, { target: { value: '999' } });
    fireEvent.blur(hueInput);
    fireEvent.change(hueInput, { target: { value: '120' } });
    fireEvent.compositionEnd(hueInput);
  });
  const savedColor = (JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0].vars['--p-primary-bg'];
  expect(savedColor).not.toBe('#654321');
  expect(hueInput.value).toBe('120');
});

it('keeps save failure and retry separate from unrelated operational errors', async () => {
  const user = userEvent.setup();
  const initial: CustomTheme = { id: 'custom-8', name: '오류 분리', base: 'light', scheme: 'light', vars: { '--p-primary-bg': '#123456' } };
  const storage = savedCustomStorage(initial);
  const realSetItem = storage.setItem.bind(storage);
  let fail = true;
  storage.setItem = (key, value) => {
    if (fail) throw new Error('quota exceeded');
    realSetItem(key, value);
  };
  vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText: async () => { throw new Error('clipboard denied'); } } });
  mountTheme(<ThemeEditor current={initial} rules={rules} />, storage);

  await user.click(screen.getByRole('button', { name: '라이트 상태색·그림자 기본값' }));
  await user.click(await screen.findByRole('option', { name: '다크' }));
  expect(screen.getByRole('alert').textContent).toContain('quota exceeded');
  expect(screen.getByRole('button', { name: '다시 시도' })).toBeTruthy();

  await user.click(screen.getByRole('button', { name: 'CSS로 복사' }));
  await waitFor(() => expect(screen.getAllByRole('alert')).toHaveLength(2));
  const alerts = screen.getAllByRole('alert');
  expect(alerts[0].textContent).toContain('quota exceeded');
  expect(within(alerts[0]).getByRole('button', { name: '다시 시도' })).toBeTruthy();
  expect(alerts[1].textContent).toContain('clipboard denied');
  expect(within(alerts[1]).queryByRole('button', { name: '다시 시도' })).toBeNull();

  const ratio = screen.getByRole('slider', { name: '상태 바탕 = 상태색을 바탕에 얹는 양' });
  fireEvent.change(ratio, { target: { value: '20' } });
  await waitFor(() => expect(screen.getAllByRole('alert')).toHaveLength(1));
  expect(screen.getByRole('alert').textContent).toContain('quota exceeded');

  fail = false;
  await user.click(screen.getByRole('button', { name: '다시 시도' }));
  expect(screen.queryByRole('alert')).toBeNull();
  expect(root().dataset.scheme).toBe('dark');
  expect((JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0].scheme).toBe('dark');
});

it('restores trigger focus on Escape after palette, Back, and source pick and tabs around trigger in non-modal palette', async () => {
  const user = userEvent.setup();
  const initial: CustomTheme = { id: 'custom-9', name: '포커스 테마', base: 'light', scheme: 'light', vars: { '--p-primary-bg': '#123456', '--p-link-text': '#000000' } };
  mountTheme(<ThemeEditor current={initial} rules={rules} />, savedCustomStorage(initial));
  const primary = screen.getByRole('button', { name: /^주 버튼$/ }) as HTMLButtonElement;
  const parts = [...document.querySelectorAll<HTMLButtonElement>('.theme-sample-part')];
  const primaryIndex = parts.indexOf(primary);
  expect(primaryIndex).toBeGreaterThan(0);

  await openPalette('주 버튼', '배경');
  await user.keyboard('{Escape}');
  await waitFor(() => expect(document.activeElement).toBe(primary));

  const backPalette = await openPalette('주 버튼', '배경');
  await user.click(within(backPalette).getByRole('button', { name: '뒤로' }));
  await screen.findByRole('dialog', { name: '주 버튼' });
  await user.keyboard('{Escape}');
  await waitFor(() => expect(document.activeElement).toBe(primary));

  const link = screen.getByRole('button', { name: /^링크$/ });
  const linkPalette = await openPalette('링크', '글자');
  await user.click(within(linkPalette).getByRole('button', { name: '연결' }));
  await pickSource('주 버튼', '배경');
  await screen.findByRole('dialog', { name: '색 팔레트' });
  await user.keyboard('{Escape}');
  await waitFor(() => expect(document.activeElement).toBe(link));

  const tabOut = await openPalette('주 버튼', '배경');
  await user.click(within(tabOut).getByRole('textbox', { name: '16진수' }));
  await user.tab();
  expect(document.activeElement).toBe(parts[primaryIndex + 1]);
  expect(screen.queryByRole('dialog', { name: '색 팔레트' })).toBeNull();

  const sharedPalette = await openPalette('주 버튼', '배경');
  await user.click(within(sharedPalette).getByRole('button', { name: '자동' }));
  const sharedBtn = await within(sharedPalette).findByRole('button', { name: '공통 색 바꾸기' });
  sharedBtn.focus();
  await user.keyboard('{Enter}');
  await waitFor(() => expect(within(sharedPalette).queryByRole('button', { name: '공통 색 바꾸기' })).toBeNull());
  expect(sharedPalette.contains(document.activeElement)).toBe(true);
  await user.keyboard('{Escape}');
  await waitFor(() => expect(document.activeElement).toBe(primary));
  expect(screen.queryByRole('dialog', { name: '색 팔레트' })).toBeNull();
});
