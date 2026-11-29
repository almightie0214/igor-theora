import type { Scheme, ThemeEdit, ThemeRule } from './variables';
import { baseRules } from './variables';

export type CustomTheme = { id: string; name: string; base: string; scheme: Scheme; vars: Record<string, string> };

function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === 'object' && !Array.isArray(value);
}

function isCustomTheme(value: unknown, baseIds: readonly string[]): value is CustomTheme {
  if (!isRecord(value)) return false;
  const { id, name, base, scheme, vars } = value;
  return typeof id === 'string' && typeof name === 'string'
    && baseIds.includes(base as string)
    && (scheme === 'light' || scheme === 'dark') && isRecord(vars)
    && Object.values(vars).every(item => typeof item === 'string');
}

export function parseCustomThemes(stored: string | null, baseIds: readonly string[]): CustomTheme[] {
  try {
    const list: unknown = JSON.parse(stored ?? '[]');
    return Array.isArray(list) ? list.filter(value => isCustomTheme(value, baseIds)) : [];
  } catch { return []; }
}

export function serializeCustomThemes(themes: readonly CustomTheme[]): string {
  return JSON.stringify(themes);
}

export function saveCustom(themes: readonly CustomTheme[], theme: CustomTheme): CustomTheme[] {
  const list = [...themes], at = list.findIndex(item => item.id === theme.id);
  if (at < 0) list.push(theme);
  else list[at] = theme;
  return list;
}

export function deleteCustom(themes: readonly CustomTheme[], id: string): CustomTheme[] {
  return themes.filter(theme => theme.id !== id);
}

export function themeCSS(name: string, edit: ThemeEdit, rules: readonly ThemeRule[]): string {
  let slug = name.trim().toLowerCase().replace(/[^a-z0-9가-힣_-]+/g, '-') || 'theme';
  if (!/^[a-z_가-힣]/.test(slug)) slug = 'theme-' + slug;
  const vars = { ...baseRules(rules, edit.base), ...edit.vars, 'color-scheme': edit.scheme };
  return `[data-palette=${slug}]{${Object.entries(vars).map(([key, value]) => `${key}:${value};`).join('')}}`;
}
