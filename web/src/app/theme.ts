import { t } from './language';

type Scheme = 'light' | 'dark';
type BuiltInTheme = { id: string; label: () => string; scheme: Scheme };
export type CustomTheme = { id: string; name: string; base: string; scheme: Scheme; vars: Record<string, string> };

export const builtInThemes: readonly BuiltInTheme[] = [
  { id: 'light', label: () => t('기본 라이트'), scheme: 'light' },
  { id: 'dark', label: () => t('기본 다크'), scheme: 'dark' },
  { id: 'paper-clay', label: () => t('점토'), scheme: 'light' },
  { id: 'parchment', label: () => t('양피지'), scheme: 'light' },
  { id: 'newsprint', label: () => t('신문'), scheme: 'light' },
  { id: 'mint', label: () => t('민트'), scheme: 'light' },
  { id: 'apricot', label: () => t('살구'), scheme: 'light' },
  { id: 'plum-ink', label: () => t('자주'), scheme: 'light' },
  { id: 'raspberry', label: () => t('산딸기'), scheme: 'light' },
  { id: 'grass', label: () => t('잔디'), scheme: 'light' },
  { id: 'lavender', label: () => t('라벤더'), scheme: 'light' },
  { id: 'peach', label: () => t('복숭아'), scheme: 'light' },
  { id: 'moss', label: () => t('이끼'), scheme: 'light' },
  { id: 'lime-void', label: () => t('라임'), scheme: 'dark' },
  { id: 'emerald', label: () => t('에메랄드'), scheme: 'dark' },
  { id: 'coral-void', label: () => t('산호'), scheme: 'dark' },
  { id: 'plum', label: () => t('자두'), scheme: 'dark' },
  { id: 'walnut', label: () => t('호두'), scheme: 'dark' },
  { id: 'deep-sea', label: () => t('심해'), scheme: 'dark' },
  { id: 'night-sky', label: () => t('밤하늘'), scheme: 'dark' },
  { id: 'deep-green', label: () => t('심록'), scheme: 'dark' },
  { id: 'stage', label: () => t('무대'), scheme: 'dark' },
  { id: 'graphite', label: () => t('흑연'), scheme: 'dark' },
  { id: 'paper-plane', label: () => t('종이비행기'), scheme: 'dark' },
  { id: 'rust', label: () => t('녹'), scheme: 'dark' },
  { id: 'wine', label: () => t('포도주'), scheme: 'dark' },
  { id: 'teal-deep', label: () => t('청록'), scheme: 'dark' },
  { id: 'indigo-star', label: () => t('노랑별'), scheme: 'dark' },
];

function stored(key: string): string | null {
  try { return localStorage.getItem(key); }
  catch { return null; }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === 'object' && !Array.isArray(value);
}

function isCustomTheme(value: unknown): value is CustomTheme {
  if (!isRecord(value)) return false;
  const { id, name, base, scheme, vars } = value;
  return typeof id === 'string' && typeof name === 'string'
    && builtInThemes.some(theme => theme.id === base)
    && (scheme === 'light' || scheme === 'dark') && isRecord(vars)
    && Object.values(vars).every(item => typeof item === 'string');
}

export function customThemes(): CustomTheme[] {
  try {
    const list: unknown = JSON.parse(stored('customThemes') ?? '[]');
    return Array.isArray(list) ? list.filter(isCustomTheme) : [];
  } catch { return []; }
}

const colorFunctions = new Set(['var', 'color-mix', 'color', 'rgb', 'rgba', 'hsl', 'hsla']);

function isThemeVariable(key: string, value: string) {
  // Stored tokens supply colors and ratios, never declarations or resource URLs.
  return /^--[\w-]+$/.test(key) && /^[-#%,()./\w\s]+$/.test(value)
    && Array.from(value.matchAll(/([\w-]+)\(/g), match => match[1].toLowerCase())
      .every(fn => colorFunctions.has(fn));
}

const appliedVariables = new Set<string>();

function applyVariables(root: HTMLElement, variables: Record<string, string>) {
  for (const key of appliedVariables) root.style.removeProperty(key);
  appliedVariables.clear();
  for (const [key, value] of Object.entries(variables)) {
    if (!isThemeVariable(key, value)) continue;
    // Individual CSSOM properties work under the strict style CSP.
    root.style.setProperty(key, value);
    appliedVariables.add(key);
  }
}

export function applyTheme(id: string | null) {
  const root = document.documentElement;
  const builtIn = builtInThemes.find(theme => theme.id === id);
  const custom = builtIn ? undefined : customThemes().find(theme => theme.id === id);
  const theme = builtIn ?? custom ?? builtInThemes[0];
  root.dataset.theme = custom?.base ?? theme.id;
  root.dataset.scheme = theme.scheme;
  applyVariables(root, custom?.vars ?? {});
  document.querySelector('meta[name="theme-color"]')?.setAttribute('content', window.getComputedStyle(document.body).backgroundColor);
}

export function startTheme() { applyTheme(stored('theme')); }
