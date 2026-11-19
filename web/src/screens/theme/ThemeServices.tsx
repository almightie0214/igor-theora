import { createContext, useContext, useEffect, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { applyThemeValue, builtInThemes } from '../../app/theme';
import type { CustomTheme } from '../../app/theme';
import { useReload } from '../../header/ReloadBoundary';
import { parseCustomThemes, saveCustom, deleteCustom, serializeCustomThemes } from './calc/custom';
import type { ThemeEdit } from './calc/variables';

export type Theme = { id: string; name: string; base?: string; scheme: 'light' | 'dark'; vars?: Record<string, string> };
export type ThemeStorage = Pick<Storage, 'getItem' | 'setItem'>;
type Service = {
  themes: Theme[]; selected: Theme; select: (id: string) => void;
  save: (theme: CustomTheme) => void; remove: (theme: CustomTheme) => void;
  preview: (theme?: Theme) => void; edit: (draft?: ThemeEdit) => void; dirty: (value: boolean) => void;
};
const Context = createContext<Service | null>(null);
export function useThemes() {
  const service = useContext(Context);
  if (!service) throw new Error('ThemeServices required');
  return service;
}
function read(storage: ThemeStorage, key: string) { try { return storage.getItem(key); } catch { return null; } }
export function ThemeServices({ children, storage = localStorage }: { children: ReactNode; storage?: ThemeStorage }) {
  const [custom, setCustom] = useState(() => parseCustomThemes(read(storage, 'customThemes'), builtInThemes.map(theme => theme.id)));
  const [id, setId] = useState(() => read(storage, 'theme') ?? 'light');
  const draft = useRef<ThemeEdit | undefined>(undefined), changed = useRef(false);
  const { register } = useReload();
  const themes: Theme[] = [...builtInThemes.map(theme => ({ ...theme, name: theme.label() })), ...custom];
  const selected = themes.find(theme => theme.id === id) ?? themes[0];
  useEffect(() => register({ settle: async () => {}, dirty: () => changed.current }), [register]);
  const paint = (theme: Theme | ThemeEdit) => {
    const edit = { base: 'base' in theme && theme.base ? theme.base : (theme as Theme).id, scheme: theme.scheme, vars: theme.vars ?? {} };
    applyThemeValue(edit);
  };
  const restore = () => paint(draft.current ?? selected);
  const select = (next: string) => {
    storage.setItem('theme', next);
    draft.current = undefined; changed.current = false; setId(next);
    paint(themes.find(theme => theme.id === next) ?? themes[0]);
  };
  const save = (theme: CustomTheme) => {
    const next = saveCustom(custom, theme);
    storage.setItem('customThemes', serializeCustomThemes(next));
    setCustom(next); storage.setItem('theme', theme.id); setId(theme.id);
    draft.current = undefined; changed.current = false; paint(theme);
  };
  const remove = (theme: CustomTheme) => {
    const next = deleteCustom(custom, theme.id);
    storage.setItem('customThemes', serializeCustomThemes(next));
    setCustom(next); select(theme.base);
  };
  return <Context value={{ themes, selected, select, save, remove,
    preview: theme => { if (theme) paint(theme); else restore(); },
    edit: next => { draft.current = next; restore(); }, dirty: value => { changed.current = value; },
  }}>{children}</Context>;
}
