import { createContext, useCallback, useContext, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { applyThemeValue, builtInThemes } from '../../app/theme';
import type { CustomTheme } from '../../app/theme';
import { parseCustomThemes, saveCustom, deleteCustom, serializeCustomThemes } from './calc/custom';
import type { ThemeEdit } from './calc/variables';

export type Theme = { id: string; name: string; base?: string; scheme: 'light' | 'dark'; vars?: Record<string, string> };
export type ThemeStorage = Pick<Storage, 'getItem' | 'setItem'>;
export type SelectResult = { ok: true } | { ok: false; error: string; retry?: () => SelectResult };
type Service = {
  themes: Theme[]; selected: Theme; select: (id: string) => SelectResult;
  save: (theme: CustomTheme) => void; remove: (theme: CustomTheme) => void;
  preview: (theme?: Theme) => void; edit: (draft?: ThemeEdit) => void;
  registerBeforeSelect: (fn: () => SelectResult) => () => void;
};
const Context = createContext<Service | null>(null);
export function useThemes() {
  const service = useContext(Context);
  if (!service) throw new Error('ThemeServices required');
  return service;
}
function read(storage: ThemeStorage, key: string) { try { return storage.getItem(key); } catch { return null; } }
const allThemes = (custom: CustomTheme[]): Theme[] => [...builtInThemes.map(theme => ({ ...theme, name: theme.label() })), ...custom];
export function ThemeServices({ children, storage = localStorage }: { children: ReactNode; storage?: ThemeStorage }) {
  const [custom, setCustom] = useState(() => parseCustomThemes(read(storage, 'customThemes'), builtInThemes.map(theme => theme.id)));
  const [id, setId] = useState(() => read(storage, 'theme') ?? 'light');
  const customRef = useRef(custom), idRef = useRef(id), draft = useRef<ThemeEdit | undefined>(undefined);
  const beforeSelect = useRef<(() => SelectResult) | null>(null);
  const themes = allThemes(custom);
  const selected = themes.find(theme => theme.id === id) ?? themes[0];
  const paint = (theme: Theme | ThemeEdit) => {
    const edit = { base: 'base' in theme && theme.base ? theme.base : (theme as Theme).id, scheme: theme.scheme, vars: theme.vars ?? {} };
    applyThemeValue(edit);
  };
  const restore = () => {
    const list = allThemes(customRef.current);
    paint(draft.current ?? (list.find(theme => theme.id === idRef.current) ?? list[0]));
  };
  const applySelect = (next: string) => {
    try { storage.setItem('theme', next); } catch (failure) { restore(); throw failure; }
    draft.current = undefined; idRef.current = next; setId(next);
    const list = allThemes(customRef.current);
    paint(list.find(theme => theme.id === next) ?? list[0]);
  };
  const select = (next: string): SelectResult => {
    const pre = beforeSelect.current?.();
    if (pre && !pre.ok) { restore(); return pre; }
    applySelect(next);
    return { ok: true };
  };
  const save = (theme: CustomTheme) => {
    const next = saveCustom(customRef.current, theme);
    storage.setItem('customThemes', serializeCustomThemes(next));
    if (read(storage, 'theme') !== theme.id) storage.setItem('theme', theme.id);
    customRef.current = next; setCustom(next); idRef.current = theme.id; setId(theme.id);
    draft.current = undefined; paint(theme);
  };
  const remove = (theme: CustomTheme) => {
    const next = deleteCustom(customRef.current, theme.id);
    storage.setItem('customThemes', serializeCustomThemes(next));
    customRef.current = next; setCustom(next); applySelect(theme.base);
  };
  const registerBeforeSelect = useCallback((fn: () => SelectResult) => {
    beforeSelect.current = fn;
    return () => { if (beforeSelect.current === fn) beforeSelect.current = null; };
  }, []);
  return <Context value={{ themes, selected, select, save, remove, registerBeforeSelect,
    preview: theme => { if (theme) paint(theme); else restore(); },
    edit: next => { draft.current = next; restore(); },
  }}>{children}</Context>;
}
