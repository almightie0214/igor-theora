import { createElement } from 'react';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it } from 'vitest';
import { catalog } from './catalog';
import { ThemeEditor } from './ThemeEditor';
import type { ThemeRule } from './calc/variables';
import { inline, language, memoryStorage, mountTheme, root } from './test-helpers';

const rules: ThemeRule[] = [
  { selector: ':root,[data-palette]', vars: {
    '--mix-hover': '5%', '--mix-active': '9%', '--mix-soft': '16%', '--mix-status-text': '30%',
    '--p-check-bg': 'var(--accent-fill)', '--p-check-off-bg': 'var(--bg)',
    '--p-check-line': 'var(--line-strong)', '--p-check-icon': 'var(--on-accent)',
    '--p-input-bg': 'var(--bg)', '--p-input-line': 'var(--line-strong)',
    '--p-input-focus-line': 'var(--accent)', '--p-input-error-line': 'var(--danger)',
    '--p-toast-success-icon': 'var(--done-icon)', '--p-toast-warning-icon': 'var(--warn-icon)',
    '--p-provider-vertex-icon': 'var(--accent)',
  } },
  { selector: '[data-scheme=light]', vars: {
    '--bg': '#ffffff', '--bg-sub': '#f7f7f8', '--line': '#e6e6ea', '--line-strong': '#d4d5dc',
    '--text': '#1c1c1f', '--text-sub': '#62636c', '--muted': '#6f717c',
    '--accent': '#5b5bd6', '--accent-text': '#4848b8', '--accent-fill': '#5b5bd6', '--on-accent': '#ffffff',
    '--done-icon': '#16a34a', '--warn-icon': '#d97706', '--danger': '#e5484d',
  } },
  { selector: '[data-palette=light]', vars: { '--bg': '#ffffff', '--text': '#1c1c1f', '--accent': '#5b5bd6' } },
];
const current = { id: 'light', name: '기본 라이트', scheme: 'light' as const };

afterEach(() => {
  root().removeAttribute('style');
  root().removeAttribute('data-palette');
  root().removeAttribute('data-scheme');
});

async function pickRole(user: ReturnType<typeof userEvent.setup>, part: string, role: string) {
  await user.click(await screen.findByRole('button', { name: new RegExp(`^${part}$`) }));
  const roles = await screen.findByRole('dialog', { name: part });
  await user.click(within(roles).getByRole('button', { name: `${part} · ${role}` }));
  return screen.findByRole('dialog', { name: '색 팔레트' });
}

it('exposes unique selectable part ids and maps renamed toast, checkbox, input, and vertex roles', () => {
  language();
  const { parts, tokens } = catalog();
  const ids = parts.map(part => part.id);
  expect(new Set(ids).size).toBe(ids.length);
  expect(tokens.length).toBeGreaterThan(0);

  const byId = new Map(parts.map(part => [part.id, part]));
  expect(byId.get('check')?.roles).toEqual({
    bg: '--p-check-bg', icon: '--p-check-icon', line: '--p-check-line',
  });
  expect(byId.get('check-off')?.roles).toEqual({ bg: '--p-check-off-bg' });
  expect(byId.get('input')?.roles).toEqual({ bg: '--p-input-bg', line: '--p-input-line' });
  expect(byId.get('input-focus')?.roles).toEqual({ line: '--p-input-focus-line' });
  expect(byId.get('input-error')?.roles).toEqual({ line: '--p-input-error-line' });
  expect(byId.get('toast-done')?.roles.icon).toBe('--p-toast-success-icon');
  expect(byId.get('toast-warn')?.roles.icon).toBe('--p-toast-warning-icon');
  expect(byId.get('provider-vertex')?.roles.icon).toBe('--p-provider-vertex-icon');
  expect(byId.get('chat-message')?.roles.bg).toBe('--p-chat-message-bg');
  expect(byId.has('chat-answer')).toBe(false);
  expect(byId.has('bottom-nav')).toBe(false);
  expect(byId.has('bottom-nav-on')).toBe(false);
  expect(byId.has('chat-action')).toBe(false);
});

it.each([
  ['체크박스', '배경', '--p-check-bg', '#114477'],
  ['체크박스', '아이콘', '--p-check-icon', '#f1f5f9'],
  ['체크박스', '테두리', '--p-check-line', '#334155'],
  ['빈 체크박스', '배경', '--p-check-off-bg', '#eef2ff'],
  ['입력칸', '배경', '--p-input-bg', '#fafafa'],
  ['완료 토스트 아이콘', '아이콘', '--p-toast-success-icon', '#15803d'],
  ['경고 토스트 아이콘', '아이콘', '--p-toast-warning-icon', '#b45309'],
  ['vertex 제공자 아이콘', '아이콘', '--p-provider-vertex-icon', '#2563eb'],
])('edits, saves, restores, and resets %s · %s (%s) through ThemeEditor', async (part, role, key, value) => {
  const user = userEvent.setup(), storage = memoryStorage({ theme: 'light' });
  const first = mountTheme(createElement(ThemeEditor, { current, rules }), storage);

  const palette = await pickRole(user, part, role);
  await user.click(within(palette).getByRole('button', { name: '직접' }));
  const hex = within(palette).getByRole('textbox', { name: '16진수' });
  await user.clear(hex);
  await user.type(hex, value);
  expect(inline(key)).toBe(value);
  await user.keyboard('{Escape}');

  await user.click(screen.getByRole('button', { name: '저장' }));
  const saved = JSON.parse(storage.data.get('customThemes')!) as { id: string; name: string; scheme: 'light' | 'dark'; vars: Record<string, string> }[];
  expect(saved).toHaveLength(1);
  expect(saved[0].vars[key]).toBe(value);
  first.unmount();

  mountTheme(createElement(ThemeEditor, { current: saved[0], rules }), storage);
  expect(inline(key)).toBe(value);
  const restored = await pickRole(user, part, role);
  await user.click(within(restored).getByRole('button', { name: '자동' }));
  expect(inline(key)).toBe('');
});
