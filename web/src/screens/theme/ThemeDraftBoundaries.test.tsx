import { useState } from 'react';
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it, vi } from 'vitest';
import { useAddress } from '../../app/navigation';
import { useApi } from '../../data';
import { base } from '../../data/test-helpers';
import { Actions, ActionsContext } from '../../header/actions';
import { SideMenu, SideMenuEngineProvider } from '../../shell/SideMenu';
import { UsagePanelProvider } from '../usage/UsagePanel';
import { ThemeEditor } from './ThemeEditor';
import { ThemeSettings } from './settings';
import { inline, memoryStorage, mountTheme, root } from './test-helpers';
import { hsvOf } from './calc/colors';
import type { CustomTheme } from './calc/custom';
import type { ThemeRule } from './calc/variables';

const rules: ThemeRule[] = [
  { selector: ':root,[data-palette]', vars: { '--p-primary-bg': 'var(--accent-fill)', '--p-link-text': 'var(--accent-text)' } },
  { selector: '[data-scheme=light]', vars: { '--bg': '#ffffff', '--text': '#1c1c1f', '--accent': '#5b5bd6', '--accent-text': '#4848b8', '--accent-fill': '#5b5bd6' } },
  { selector: '[data-palette=light]', vars: { '--bg': '#ffffff', '--text': '#1c1c1f', '--accent': '#5b5bd6' } },
];
const builtin = { id: 'light', name: '기본 라이트', scheme: 'light' as const };
afterEach(() => { root().removeAttribute('style'); root().removeAttribute('data-palette'); root().removeAttribute('data-scheme'); vi.restoreAllMocks(); });

function savedStorage(theme: CustomTheme) {
  const storage = memoryStorage({ theme: theme.id, customThemes: JSON.stringify([theme]) });
  storage.writes.length = 0;
  return storage;
}
async function openPalette(part = '주 버튼', role = '배경') {
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: new RegExp(`^${part}$`) }));
  const roles = await screen.findByRole('dialog', { name: part });
  await user.click(within(roles).getByRole('button', { name: `${part} · ${role}` }));
  return screen.findByRole('dialog', { name: '색 팔레트' });
}
function pushPage(store: ReturnType<typeof mountTheme>['store'], page: string) {
  const snap = base('A'), first = snap.sources[0];
  act(() => {
    store.base({ ...snap, sources: [{ ...first, snapshot: { ...first.snapshot, engine: { ui_revision: `rev-${page}`, ui_page: page, ui_style: 'style-1' } } }] });
  });
}

it('settles valid hex, HSV, and startPick drafts on Escape/transition without stale reload guards', async () => {
  const user = userEvent.setup();
  const initial: CustomTheme = { id: 'custom-1', name: '정산 테마', base: 'light', scheme: 'light', vars: { '--p-primary-bg': '#123456' } };
  const storage = savedStorage(initial);
  let reloads = 0;
  const { store } = mountTheme(<ThemeEditor current={initial} rules={rules} />, storage, () => { reloads++; });
  pushPage(store, 'page-1');

  const first = await openPalette();
  const hex = within(first).getByRole('textbox', { name: '16진수' }) as HTMLInputElement;
  await user.clear(hex);
  await user.type(hex, '#654321');
  expect(storage.writes).toEqual([]);
  await user.keyboard('{Escape}');
  expect(screen.queryByRole('dialog', { name: '색 팔레트' })).toBeNull();
  expect((JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0].vars['--p-primary-bg']).toBe('#654321');
  expect(inline('--p-primary-bg')).toBe('#654321');

  const second = await openPalette();
  expect(second.querySelector('.theme-raw')?.textContent).toBe('#654321');
  expect((within(second).getByRole('textbox', { name: '16진수' }) as HTMLInputElement).value).toBe('#654321');
  const hue = within(second).getByRole('textbox', { name: '색상 값' }) as HTMLInputElement;
  await user.clear(hue);
  await user.type(hue, '120');
  await user.keyboard('{Escape}');
  const afterHue = (JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0].vars['--p-primary-bg'];
  expect(Math.round(hsvOf(afterHue).h)).toBe(120);
  expect(inline('--p-primary-bg')).toBe(afterHue);

  const third = await openPalette();
  const hex3 = within(third).getByRole('textbox', { name: '16진수' }) as HTMLInputElement;
  await user.clear(hex3);
  await user.type(hex3, '#224466');
  // Simulate touch tap on 가져오기 without preceding input blur.
  const importBtn = within(third).getByRole('button', { name: '가져오기' });
  fireEvent.pointerDown(importBtn, { button: 0, pointerId: 1, pointerType: 'touch' });
  fireEvent.pointerUp(importBtn, { button: 0, pointerId: 1, pointerType: 'touch' });
  expect(document.activeElement).toBe(hex3);
  fireEvent.click(importBtn, { button: 0 });
  await screen.findByText('가져올 부분을 누르세요 · Esc 취소');
  await user.keyboard('{Escape}');
  expect((JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0].vars['--p-primary-bg']).toBe('#224466');
  expect(inline('--p-primary-bg')).toBe('#224466');

  // After all three Escape/startPick settlements, no stale reload draft remains.
  pushPage(store, 'page-2');
  await waitFor(() => expect(reloads).toBe(1));
  expect(screen.queryByRole('dialog', { name: '새로고침' })).toBeNull();
});

it('records errors, reverts preview, and keeps reload guard when Escape closes invalid hex or HSV before blur', async () => {
  const user = userEvent.setup();
  const initial: CustomTheme = { id: 'custom-2', name: '무효 정산', base: 'light', scheme: 'light', vars: { '--p-primary-bg': '#123456' } };
  const storage = savedStorage(initial);
  let reloads = 0;
  const { store } = mountTheme(<ThemeEditor current={initial} rules={rules} />, storage, () => { reloads++; });
  pushPage(store, 'page-1');

  const first = await openPalette();
  const hex = within(first).getByRole('textbox', { name: '16진수' }) as HTMLInputElement;
  await user.clear(hex);
  await user.type(hex, '#654321');
  expect(inline('--p-primary-bg')).toBe('#654321');
  await user.clear(hex);
  await user.type(hex, '#123');
  await user.keyboard('{Escape}');
  expect(storage.writes).toEqual([]);
  expect(inline('--p-primary-bg')).toBe('#123456');

  pushPage(store, 'page-2');
  const confirm = await screen.findByRole('dialog', { name: '새로고침' });
  expect(reloads).toBe(0);
  await user.click(within(confirm).getByRole('button', { name: '취소' }));
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '새로고침' })).toBeNull());

  const reopened = await openPalette();
  expect((within(reopened).getByRole('textbox', { name: '16진수' }) as HTMLInputElement).value).toBe('#123');
  expect(within(reopened).getByText('#RRGGBB 형식으로 입력하세요.')).toBeTruthy();

  // Clicking the already-active 직접 button must not wipe the invalid draft.
  await user.click(within(reopened).getByRole('button', { name: '직접' }));
  expect((within(reopened).getByRole('textbox', { name: '16진수' }) as HTMLInputElement).value).toBe('#123');

  const hue = within(reopened).getByRole('textbox', { name: '색상 값' }) as HTMLInputElement;
  await user.clear(hue);
  await user.type(hue, '999');
  await user.keyboard('{Escape}');
  expect(storage.writes).toEqual([]);
  const reopenedHue = await openPalette();
  expect((within(reopenedHue).getByRole('textbox', { name: '색상 값' }) as HTMLInputElement).value).toBe('999');
  expect(within(reopenedHue).getByText('0~360 정수를 입력하세요.')).toBeTruthy();
});

it('blocks built-in Save while invalid color drafts exist and includes valid HSV settled on Escape', async () => {
  const user = userEvent.setup();
  const storage = memoryStorage({ theme: 'light' });
  storage.writes.length = 0;
  mountTheme(<ThemeEditor current={builtin} rules={rules} />, storage);

  const palette = await openPalette();
  await user.click(within(palette).getByRole('button', { name: '직접' }));
  const hex = within(palette).getByRole('textbox', { name: '16진수' }) as HTMLInputElement;
  await user.clear(hex);
  await user.type(hex, '#123');
  await user.click(screen.getByRole('button', { name: '저장' }));
  expect(storage.data.has('customThemes')).toBe(false);
  expect(screen.getByRole('button', { name: '저장' })).toBeTruthy();
  expect((within(palette).getByRole('textbox', { name: '16진수' }) as HTMLInputElement).value).toBe('#123');
  expect(within(palette).getByText('#RRGGBB 형식으로 입력하세요.')).toBeTruthy();

  // Fix hex to valid, enter invalid HSV, and verify Save is still blocked.
  await user.clear(hex);
  await user.type(hex, '#204080');
  await user.keyboard('{Enter}');
  const hue = within(palette).getByRole('textbox', { name: '색상 값' }) as HTMLInputElement;
  await user.clear(hue);
  await user.type(hue, '999');
  await user.click(screen.getByRole('button', { name: '저장' }));
  expect(storage.data.has('customThemes')).toBe(false);
  expect((within(palette).getByRole('textbox', { name: '색상 값' }) as HTMLInputElement).value).toBe('999');
  expect(within(palette).getByText('0~360 정수를 입력하세요.')).toBeTruthy();

  // Fix HSV channel, then edit 명도 값 and close with Escape before Save.
  await user.clear(hue);
  await user.type(hue, '210');
  await user.keyboard('{Enter}');
  const brightness = within(palette).getByRole('textbox', { name: '명도 값' }) as HTMLInputElement;
  await user.clear(brightness);
  await user.type(brightness, '50');
  await user.keyboard('{Escape}');
  expect(screen.queryByRole('dialog', { name: '색 팔레트' })).toBeNull();

  await user.click(screen.getByRole('button', { name: '저장' }));
  const saved = JSON.parse(storage.data.get('customThemes')!) as CustomTheme[];
  expect(saved).toHaveLength(1);
  expect(Math.round(hsvOf(saved[0].vars['--p-primary-bg']).v * 100)).toBe(50);
});

it('preserves an uncommitted custom theme name across ColorArea drag save and save failure', async () => {
  const user = userEvent.setup();
  const initial: CustomTheme = { id: 'custom-3', name: '원래 이름', base: 'light', scheme: 'light', vars: { '--p-primary-bg': '#123456' } };
  let fail = false;
  const baseStorage = savedStorage(initial);
  const storage = {
    data: baseStorage.data,
    writes: baseStorage.writes,
    getItem: (key: string) => baseStorage.getItem(key),
    setItem: (key: string, value: string) => {
      if (fail) throw new Error('disk full');
      baseStorage.setItem(key, value);
    },
  };
  let reloads = 0;
  const { store } = mountTheme(<ThemeEditor current={initial} rules={rules} />, storage, () => { reloads++; });
  pushPage(store, 'page-1');

  const palette = await openPalette();
  const hex = within(palette).getByRole('textbox', { name: '16진수' }) as HTMLInputElement;
  await user.clear(hex);
  await user.type(hex, '#123');
  // Focus 이름 so the palette stays open on the invalid hex while 이름 holds an uncommitted draft.
  const nameInput = screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement;
  await user.clear(nameInput);
  await user.type(nameInput, '작성 중 이름');
  expect(document.activeElement).toBe(nameInput);

  const area = palette.querySelector('.theme-color-area') as HTMLDivElement;
  area.getBoundingClientRect = () => new DOMRect(0, 0, 100, 100);
  area.setPointerCapture = () => {};
  fireEvent.pointerDown(area, { button: 0, pointerId: 1, clientX: 80, clientY: 20 });
  fireEvent.pointerUp(area, { button: 0, pointerId: 1, clientX: 80, clientY: 20 });

  const savedAfterDrag = JSON.parse(storage.data.get('customThemes')!) as CustomTheme[];
  expect(savedAfterDrag[0].name).toBe('원래 이름');
  expect(savedAfterDrag[0].vars['--p-primary-bg']).not.toBe('#123456');
  expect(nameInput.value).toBe('작성 중 이름');

  pushPage(store, 'page-2');
  const confirm = await screen.findByRole('dialog', { name: '새로고침' });
  expect(reloads).toBe(0);
  await user.click(within(confirm).getByRole('button', { name: '취소' }));
  await waitFor(() => expect(screen.queryByRole('dialog', { name: '새로고침' })).toBeNull());

  // Failed ColorArea drag save must also preserve the uncommitted 이름 draft.
  fail = true;
  fireEvent.pointerDown(area, { button: 0, pointerId: 2, clientX: 20, clientY: 80 });
  fireEvent.pointerUp(area, { button: 0, pointerId: 2, clientX: 20, clientY: 80 });
  expect(screen.getByRole('alert').textContent).toContain('disk full');
  expect(nameInput.value).toBe('작성 중 이름');

  // Committing the name later saves the new name and retrying the failed edit keeps it.
  fail = false;
  nameInput.focus();
  await user.keyboard('{Enter}');
  expect((JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0].name).toBe('작성 중 이름');
  await user.click(screen.getByRole('button', { name: '다시 시도' }));
  const finalSaved = JSON.parse(storage.data.get('customThemes')!) as CustomTheme[];
  expect(finalSaved[0].name).toBe('작성 중 이름');
  expect(finalSaved[0].vars['--p-primary-bg']).not.toBe(savedAfterDrag[0].vars['--p-primary-bg']);
});

it('keeps sibling invalid hex or HSV drafts intact across individual commits and built-in Save', async () => {
  const user = userEvent.setup();
  const initial: CustomTheme = { id: 'custom-4', name: '형제 검증', base: 'light', scheme: 'light', vars: { '--p-primary-bg': '#123456' } };
  const storage = savedStorage(initial);
  const customView = mountTheme(<ThemeEditor current={initial} rules={rules} />, storage);

  const palette = await openPalette();
  const hex = within(palette).getByRole('textbox', { name: '16진수' }) as HTMLInputElement;
  const hue = within(palette).getByRole('textbox', { name: '색상 값' }) as HTMLInputElement;
  const brightness = within(palette).getByRole('textbox', { name: '명도 값' }) as HTMLInputElement;

  await user.clear(hex);
  await user.type(hex, '#123');
  await user.clear(hue);
  await user.type(hue, '120{Enter}');
  expect(storage.writes).toEqual([]);
  expect(hex.value).toBe('#123');
  expect(within(palette).getByText('#RRGGBB 형식으로 입력하세요.')).toBeTruthy();
  expect(hue.value).toBe('120');

  await user.clear(hex);
  await user.type(hex, '#123456');
  await user.clear(brightness);
  // Fixing hex back to saved and moving focus settles the remaining valid hue draft (120).
  const hueSaved = (JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0].vars['--p-primary-bg'];
  expect(Math.round(hsvOf(hueSaved).h)).toBe(120);
  storage.writes.length = 0;
  await user.type(brightness, '999');
  await user.clear(hex);
  await user.type(hex, '#224466{Enter}');
  expect(storage.writes).toEqual([]);
  expect(inline('--p-primary-bg')).toBe(hueSaved);
  expect(brightness.value).toBe('999');
  expect(within(palette).getByText('0~100 정수를 입력하세요.')).toBeTruthy();
  expect(hex.value).toBe('#224466');

  await user.clear(brightness);
  await user.type(brightness, '50{Enter}');
  const savedHex = (JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0].vars['--p-primary-bg'];
  expect(Math.round(hsvOf(savedHex).h)).toBe(Math.round(hsvOf('#224466').h));
  expect(Math.round(hsvOf(savedHex).v * 100)).toBe(50);
  customView.unmount();

  const builtInStorage = memoryStorage({ theme: 'light' });
  mountTheme(<ThemeEditor current={builtin} rules={rules} />, builtInStorage);
  const builtInPalette = await openPalette();
  await user.click(within(builtInPalette).getByRole('button', { name: '직접' }));
  const bHex = within(builtInPalette).getByRole('textbox', { name: '16진수' }) as HTMLInputElement;
  const bHue = within(builtInPalette).getByRole('textbox', { name: '색상 값' }) as HTMLInputElement;
  await user.clear(bHex);
  await user.type(bHex, '#123');
  await user.clear(bHue);
  await user.type(bHue, '120');
  await user.click(screen.getByRole('button', { name: '저장' }));
  expect(builtInStorage.data.has('customThemes')).toBe(false);
  expect(bHex.value).toBe('#123');
  expect(within(builtInPalette).getByText('#RRGGBB 형식으로 입력하세요.')).toBeTruthy();
});

it('flushes valid custom theme name and color drafts on ThemeList touch switch and keeps delete clean', async () => {
  const user = userEvent.setup();
  const initial: CustomTheme = { id: 'custom-5', name: '원래 테마', base: 'light', scheme: 'light', vars: { '--p-primary-bg': '#123456' } };
  const storage = savedStorage(initial);
  mountTheme(<ThemeSettings />, storage);
  const touchPress = (el: Element, focused: Element) => {
    fireEvent.pointerDown(el, { button: 0, pointerId: 1, pointerType: 'touch' });
    fireEvent.pointerUp(el, { button: 0, pointerId: 1, pointerType: 'touch' });
    expect(document.activeElement).toBe(focused);
    fireEvent.click(el, { button: 0 });
  };

  const nameInput = screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement;
  await user.clear(nameInput);
  await user.type(nameInput, '터치 저장 이름');
  touchPress(screen.getByRole('button', { name: '기본 다크' }), nameInput);
  expect(storage.data.get('theme')).toBe('dark');
  expect((JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0].name).toBe('터치 저장 이름');

  await user.click(screen.getByRole('button', { name: '터치 저장 이름' }));
  expect((screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement).value).toBe('터치 저장 이름');
  const palette = await openPalette();
  const hex = within(palette).getByRole('textbox', { name: '16진수' }) as HTMLInputElement;
  await user.clear(hex);
  await user.type(hex, '#654321');
  touchPress(screen.getByRole('button', { name: '기본 다크' }), hex);
  expect(storage.data.get('theme')).toBe('dark');
  expect((JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0].vars['--p-primary-bg']).toBe('#654321');

  await user.click(screen.getByRole('button', { name: '터치 저장 이름' }));
  const paletteInvalid = await openPalette();
  const hexInvalid = within(paletteInvalid).getByRole('textbox', { name: '16진수' }) as HTMLInputElement;
  await user.clear(hexInvalid);
  await user.type(hexInvalid, '#123');
  touchPress(screen.getByRole('button', { name: '기본 다크' }), hexInvalid);
  expect(storage.data.get('theme')).toBe('dark');
  expect((JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0].vars['--p-primary-bg']).toBe('#654321');

  await user.click(screen.getByRole('button', { name: '터치 저장 이름' }));
  const nameToDelete = screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement;
  await user.clear(nameToDelete);
  await user.type(nameToDelete, '지워질 이름');
  await user.click(screen.getByRole('button', { name: '삭제' }));
  const confirm = await screen.findByRole('dialog', { name: '정말 삭제' });
  await user.click(within(confirm).getByRole('button', { name: '삭제' }));
  expect(JSON.parse(storage.data.get('customThemes')!) as CustomTheme[]).toEqual([]);
  expect(storage.data.get('theme')).toBe('light');
});

it('commits remaining sibling HSV or hex drafts even when a field returns to the old saved value', async () => {
  const user = userEvent.setup();
  const baseCustom: CustomTheme = { id: 'custom-6', name: '복원 검증', base: 'light', scheme: 'light', vars: { '--p-primary-bg': '#123456' } };
  const s1 = savedStorage(baseCustom);
  const v1 = mountTheme(<ThemeEditor current={baseCustom} rules={rules} />, s1);
  const p1 = await openPalette();
  const hex1 = within(p1).getByRole('textbox', { name: '16진수' }) as HTMLInputElement;
  const hue1 = within(p1).getByRole('textbox', { name: '색상 값' }) as HTMLInputElement;
  await user.clear(hex1); await user.type(hex1, '#123');
  await user.clear(hue1); await user.type(hue1, '120{Enter}');
  expect(s1.writes).toEqual([]);
  await user.clear(hex1); await user.type(hex1, '#123456{Enter}');
  expect(Math.round(hsvOf((JSON.parse(s1.data.get('customThemes')!) as CustomTheme[])[0].vars['--p-primary-bg']).h)).toBe(120);
  v1.unmount();

  for (const finish of ['enter', 'escape'] as const) {
    const s = savedStorage(baseCustom);
    const v = mountTheme(<ThemeEditor current={baseCustom} rules={rules} />, s);
    const p = await openPalette();
    const hex = within(p).getByRole('textbox', { name: '16진수' }) as HTMLInputElement;
    const val = within(p).getByRole('textbox', { name: '명도 값' }) as HTMLInputElement;
    await user.clear(val); await user.type(val, '999');
    await user.clear(hex); await user.type(hex, '#224466{Enter}');
    expect(s.writes).toEqual([]);
    await user.clear(val); await user.type(val, finish === 'enter' ? '34{Enter}' : '34');
    if (finish === 'escape') await user.keyboard('{Escape}');
    const savedColor = (JSON.parse(s.data.get('customThemes')!) as CustomTheme[])[0].vars['--p-primary-bg'];
    expect(Math.round(hsvOf(savedColor).v * 100)).toBe(34);
    expect(Math.round(hsvOf(savedColor).s * 100)).toBe(Math.round(hsvOf('#224466').s * 100));
    v.unmount();
  }

  const bs = memoryStorage({ theme: 'light' });
  mountTheme(<ThemeEditor current={builtin} rules={rules} />, bs);
  const bp = await openPalette();
  await user.click(within(bp).getByRole('button', { name: '직접' }));
  const bHex = within(bp).getByRole('textbox', { name: '16진수' }) as HTMLInputElement;
  const bVal = within(bp).getByRole('textbox', { name: '명도 값' }) as HTMLInputElement;
  await user.clear(bVal); await user.type(bVal, '999');
  await user.clear(bHex); await user.type(bHex, '#224466{Enter}');
  await user.clear(bVal); await user.type(bVal, '0{Enter}');
  expect(bp.querySelector('.theme-raw')?.textContent).toBe('#000000');
});

it('reopens invalid palette on built-in Save and blocks touch outside close before blur', async () => {
  const user = userEvent.setup();
  const storage = memoryStorage({ theme: 'light' });
  mountTheme(<ThemeEditor current={builtin} rules={rules} />, storage);

  const p1 = await openPalette();
  await user.click(within(p1).getByRole('button', { name: '직접' }));
  const hex = within(p1).getByRole('textbox', { name: '16진수' }) as HTMLInputElement;
  await user.clear(hex); await user.type(hex, '#123');
  // Outside blur reaching the popover before input blur must validate, show the error, and keep the popover open.
  fireEvent.blur(p1, { relatedTarget: screen.getByRole('textbox', { name: '이름' }) });
  expect(document.activeElement).toBe(hex);
  expect(screen.getByRole('dialog', { name: '색 팔레트' })).toBeTruthy();
  expect(within(p1).getByText('#RRGGBB 형식으로 입력하세요.')).toBeTruthy();

  await user.keyboard('{Escape}');
  expect(screen.queryByRole('dialog', { name: '색 팔레트' })).toBeNull();
  await user.click(screen.getByRole('button', { name: '저장' }));
  expect(storage.data.has('customThemes')).toBe(false);
  const reopened = await screen.findByRole('dialog', { name: '색 팔레트' });
  expect((within(reopened).getByRole('textbox', { name: '16진수' }) as HTMLInputElement).value).toBe('#123');
  expect(within(reopened).getByText('#RRGGBB 형식으로 입력하세요.')).toBeTruthy();

  const hex2 = within(reopened).getByRole('textbox', { name: '16진수' }) as HTMLInputElement;
  await user.clear(hex2); await user.type(hex2, '#224466{Enter}');
  const hue = within(reopened).getByRole('textbox', { name: '색상 값' }) as HTMLInputElement;
  await user.clear(hue); await user.type(hue, '999');
  await user.click(within(reopened).getByRole('button', { name: '뒤로' }));
  expect(screen.queryByRole('dialog', { name: '색 팔레트' })).toBeNull();
  await user.keyboard('{Escape}');
  expect(screen.queryByRole('dialog', { name: '주 버튼' })).toBeNull();
  await user.click(screen.getByRole('button', { name: '저장' }));
  expect(storage.data.has('customThemes')).toBe(false);
  const reopenedHue = await screen.findByRole('dialog', { name: '색 팔레트' });
  expect((within(reopenedHue).getByRole('textbox', { name: '색상 값' }) as HTMLInputElement).value).toBe('999');
  expect(within(reopenedHue).getByText('0~360 정수를 입력하세요.')).toBeTruthy();
});

function SideMenuThemeHarness() {
  const api = useApi();
  const address = useAddress();
  const [actions] = useState(() => new Actions(api));
  return (
    <ActionsContext value={actions}>
      <UsagePanelProvider>
        <SideMenuEngineProvider>
          <nav aria-label="탐색">
            <SideMenu address={address} compact={false} />
          </nav>
          <ThemeSettings />
        </SideMenuEngineProvider>
      </UsagePanelProvider>
    </ActionsContext>
  );
}

const sideTrigger = () => within(screen.getByRole('navigation', { name: '탐색' })).getByRole('button', { name: /엔진|상태 확인 불가/ });
const sideMenuOpen = () => sideTrigger().getAttribute('aria-expanded') === 'true';
// happy-dom has no hit testing, so menu rows are activated the way the keyboard does it: a synthesized click.
const press = (row: HTMLElement) => act(() => { fireEvent.click(row); });
async function openSideThemeMenu(user: ReturnType<typeof userEvent.setup>) {
  const opener = sideTrigger();
  await user.click(opener);
  await waitFor(() => expect(sideMenuOpen()).toBe(true));
  const row = within(document.getElementById(opener.getAttribute('aria-controls')!)!).getByRole('menuitem', { name: /^테마(?! 수정)/ });
  press(row);
  await waitFor(() => expect(row.getAttribute('aria-expanded')).toBe('true'));
  return document.getElementById(row.getAttribute('aria-controls')!)!;
}
async function closeSideMenu(user: ReturnType<typeof userEvent.setup>) {
  await user.keyboard('{Escape}');
  await user.keyboard('{Escape}');
  await waitFor(() => expect(sideMenuOpen()).toBe(false));
}

it('restores saved preview, keeps SideMenu open, and reverts color drafts when switch fails', async () => {
  const user = userEvent.setup();
  const initial: CustomTheme = { id: 'custom-7', name: '실패 복원', base: 'light', scheme: 'light', vars: { '--p-primary-bg': '#123456' } };
  const baseStore = savedStorage(initial);
  let failMode: 'none' | 'all' | 'theme' = 'none';
  const storage = {
    data: baseStore.data, writes: baseStore.writes,
    getItem: (key: string) => baseStore.getItem(key),
    setItem: (key: string, value: string) => {
      if (failMode === 'all' || (failMode === 'theme' && key === 'theme')) throw new Error('disk full');
      baseStore.setItem(key, value);
    },
  };
  mountTheme(<SideMenuThemeHarness />, storage);
  const pressCard = (card: Element, keepFocus?: Element) => {
    fireEvent.pointerDown(card, { button: 0, pointerId: 1, pointerType: 'mouse' });
    fireEvent.pointerUp(card, { button: 0, pointerId: 1, pointerType: 'mouse' });
    if (keepFocus) expect(document.activeElement).toBe(keepFocus);
    fireEvent.click(card, { button: 0 });
  };

  // Name flush failure from ThemeList restores light preview and keeps editor error visible.
  const nameInput = screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement;
  const listDark = screen.getByRole('button', { name: '기본 다크' });
  await user.clear(nameInput); await user.type(nameInput, '실패 이름');
  failMode = 'all';
  await user.hover(listDark);
  expect(root().dataset.palette).toBe('dark');
  expect(root().dataset.scheme).toBe('dark');
  pressCard(listDark, nameInput);
  expect(root().dataset.palette).toBe('light');
  expect(root().dataset.scheme).toBe('light');
  expect(nameInput.value).toBe('실패 복원');
  expect(screen.getByRole('alert').textContent).toContain('disk full');

  // Name flush failure triggered from the SideMenu theme sub-menu restores light preview, keeps SideMenu open,
  // and exposes the save failure reason + retry row inside the sub-menu.
  const menu = await openSideThemeMenu(user);
  const menuDark = within(menu).getByRole('menuitemradio', { name: '기본 다크' });
  fireEvent.change(nameInput, { target: { value: '메뉴 실패 이름' } });
  await user.hover(menuDark);
  expect(root().dataset.palette).toBe('dark');
  press(menuDark);
  expect(root().dataset.palette).toBe('light');
  expect(root().dataset.scheme).toBe('light');
  expect(sideMenuOpen()).toBe(true);
  expect(within(menu).getByRole('alert').textContent).toContain('disk full');
  expect(within(menu).getByRole('menuitem', { name: '다시 시도' })).toBeTruthy();
  await closeSideMenu(user);

  // HSV flush failure restores saved theme and reverts the ColorControls input to saved hue.
  const p1 = await openPalette();
  const hue = within(p1).getByRole('textbox', { name: '색상 값' }) as HTMLInputElement;
  await user.clear(hue); await user.type(hue, '120');
  await user.hover(listDark);
  expect(root().dataset.palette).toBe('dark');
  pressCard(listDark, hue);
  expect(root().dataset.palette).toBe('light');
  expect(root().dataset.scheme).toBe('light');
  expect(inline('--p-primary-bg')).toBe('#123456');
  expect(hue.value).toBe(String(Math.round(hsvOf('#123456').h)));
  failMode = 'none';
  await user.click(screen.getByRole('button', { name: '다시 시도' }));
  const retriedHex = (JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0].vars['--p-primary-bg'];
  expect(Math.round(hsvOf(retriedHex).h)).toBe(120);

  // Hex preview flush failure also reverts document preview and input to saved hex.
  // Pressing 다시 시도 outside the non-modal palette closes it, so reopen before the hex case.
  const p2 = await openPalette();
  const hex = within(p2).getByRole('textbox', { name: '16진수' }) as HTMLInputElement;
  await user.clear(hex); await user.type(hex, '#654321');
  failMode = 'all';
  await user.hover(listDark);
  expect(root().dataset.palette).toBe('dark');
  pressCard(listDark, hex);
  expect(root().dataset.palette).toBe('light');
  expect(inline('--p-primary-bg')).toBe(retriedHex);
  expect(hex.value).toBe(retriedHex);
  await user.keyboard('{Escape}');
  // Resolve the editor save failure before exercising the direct theme-switch storage failure.
  failMode = 'none';
  await user.click(screen.getByRole('button', { name: '다시 시도' }));
  expect(screen.queryByRole('alert')).toBeNull();

  // Direct theme-switch storage failure in SideMenu restores preview and keeps menu open without retry.
  failMode = 'theme';
  const menu2 = await openSideThemeMenu(user);
  const menuDark2 = within(menu2).getByRole('menuitemradio', { name: '기본 다크' });
  await user.hover(menuDark2);
  expect(root().dataset.palette).toBe('dark');
  press(menuDark2);
  expect(root().dataset.palette).toBe('light');
  expect(root().dataset.scheme).toBe('light');
  expect(sideMenuOpen()).toBe(true);
  expect(within(menu2).getByRole('alert').textContent).toContain('disk full');
  expect(within(menu2).queryByRole('menuitem', { name: '다시 시도' })).toBeNull();
});

it('blocks switch after blur-induced custom save failure on real click and shows retry inside SideMenu', async () => {
  const user = userEvent.setup();
  const initial: CustomTheme = { id: 'custom-8', name: '클릭 실패', base: 'light', scheme: 'light', vars: { '--p-primary-bg': '#123456' } };
  const baseStore = savedStorage(initial);
  let failMode: 'none' | 'custom' | 'all' = 'none';
  const storage = {
    data: baseStore.data, writes: baseStore.writes,
    getItem: (key: string) => baseStore.getItem(key),
    setItem: (key: string, value: string) => {
      if (failMode === 'all' || (failMode === 'custom' && key === 'customThemes')) throw new Error('QuotaExceededError');
      baseStore.setItem(key, value);
    },
  };
  mountTheme(<SideMenuThemeHarness />, storage);

  // Real click on another ThemeCard while editing 이름: blur fails customThemes while theme write would succeed.
  const nameInput = screen.getByRole('textbox', { name: '이름' }) as HTMLInputElement;
  const listDark = screen.getByRole('button', { name: '기본 다크' });
  await user.clear(nameInput); await user.type(nameInput, '유실 금지 이름');
  failMode = 'custom';
  await user.click(listDark);
  expect(storage.data.get('theme')).toBe('custom-8');
  expect(root().dataset.palette).toBe('light');
  expect(root().dataset.scheme).toBe('light');
  expect(screen.getByRole('textbox', { name: '이름' })).toBe(nameInput);
  expect(nameInput.value).toBe('클릭 실패');
  expect(screen.getAllByRole('alert')).toHaveLength(1);
  expect(screen.getByRole('alert').textContent).toContain('QuotaExceededError');
  failMode = 'none';
  await user.click(screen.getByRole('button', { name: '다시 시도' }));
  expect((JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0].name).toBe('유실 금지 이름');
  expect(screen.queryByRole('alert')).toBeNull();

  // Real click on ThemeCard while both customThemes and theme fail must not leave a duplicate ThemeList alert.
  const p1 = await openPalette();
  const hex = within(p1).getByRole('textbox', { name: '16진수' }) as HTMLInputElement;
  await user.clear(hex); await user.type(hex, '#654321');
  failMode = 'all';
  await user.click(listDark);
  expect(storage.data.get('theme')).toBe('custom-8');
  expect(root().dataset.palette).toBe('light');
  expect(inline('--p-primary-bg')).toBe('#123456');
  expect(screen.getAllByRole('alert')).toHaveLength(1);
  failMode = 'none';
  await user.click(screen.getByRole('button', { name: '다시 시도' }));
  expect((JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0].vars['--p-primary-bg']).toBe('#654321');
  expect(screen.queryAllByRole('alert')).toEqual([]);

  // Real click on SideMenu trigger after editing 이름 blurs & fails customThemes; SideMenu theme sub-menu must show error + retry.
  await user.clear(nameInput); await user.type(nameInput, '메뉴 재시도 이름');
  failMode = 'custom';
  const menu = await openSideThemeMenu(user);
  const menuDark = within(menu).getByRole('menuitemradio', { name: '기본 다크' });
  press(menuDark);
  expect(storage.data.get('theme')).toBe('custom-8');
  expect(root().dataset.palette).toBe('light');
  expect(sideMenuOpen()).toBe(true);
  expect(within(menu).getByRole('alert').textContent).toContain('QuotaExceededError');
  failMode = 'none';
  press(within(menu).getByRole('menuitem', { name: '다시 시도' }));
  expect((JSON.parse(storage.data.get('customThemes')!) as CustomTheme[])[0].name).toBe('메뉴 재시도 이름');
  expect(within(menu).queryByRole('alert')).toBeNull();
  press(menuDark);
  expect(storage.data.get('theme')).toBe('dark');
  expect(root().dataset.palette).toBe('dark');
  await waitFor(() => expect(sideMenuOpen()).toBe(false));
});
