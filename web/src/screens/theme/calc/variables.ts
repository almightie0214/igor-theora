export type Variables = Readonly<Record<string, string>>;
export type Scheme = 'light' | 'dark';
export type ThemeRule = { selector: string; vars: Variables };
export type ThemeEdit = { base: string; scheme: Scheme; vars: Variables };
export type Mix = { source: string; amount: number; target: string };

export const ratioDefaults = {
  hover: 5, active: 9, line: 10, soft: 16, 'status-bg': 12, 'status-ink': 25, 'status-text': 30,
} as const;
export type RatioKey = keyof typeof ratioDefaults;

// CSSOM acquisition stays with the screen; order here matches the old editor.
export function normalizeSelector(selector: string): string {
  return selector.replace(/\s/g, '').replace(/\[data-(palette|scheme)=["']([^"']+)["']\]/g, '[data-$1=$2]');
}

export function baseRules(rules: readonly ThemeRule[], base: string): Record<string, string> {
  return Object.assign({}, ...rules.filter(rule => rule.selector.split(',').includes(`[data-palette=${base}]`))
    .map(rule => rule.vars));
}

export function declarations(rules: readonly ThemeRule[], base: string, scheme: Scheme): Record<string, string> {
  const vars = {};
  for (const selector of [':root', ':root,[data-palette]', `[data-scheme=${scheme}]`, `[data-palette=${base}]`]) {
    for (const rule of rules) {
      if (rule.selector.split(',').includes(selector) || rule.selector === selector) Object.assign(vars, rule.vars);
    }
  }
  return vars;
}

function references(value: string | undefined): string[] {
  return Array.from((value ?? '').matchAll(/var\(\s*(--[\w-]+)/g), match => match[1]);
}

export function cyclic(declared: Variables, overrides: Variables): boolean {
  const vars = { ...declared, ...overrides }, seen = new Set<string>(), active = new Set<string>();
  const visit = (key: string): boolean => {
    if (active.has(key)) return true;
    if (seen.has(key)) return false;
    active.add(key);
    if (references(vars[key]).some(visit)) return true;
    active.delete(key);
    seen.add(key);
    return false;
  };
  return Object.keys(vars).some(visit);
}

export function ratioAmount(key: RatioKey, edit: ThemeEdit, declared: Variables): number {
  const value = Number.parseFloat(edit.vars['--mix-' + key] || declared['--mix-' + key]);
  if (Number.isFinite(value)) return value;
  if (edit.scheme === 'dark' && key === 'line') return 14;
  if (edit.scheme === 'dark' && key === 'status-bg') return 18;
  if (edit.scheme === 'dark' && key === 'status-ink') return 0;
  return ratioDefaults[key];
}

export function partDefault(key: string, declared: Variables): string | undefined {
  return declared[key]?.match(/^var\((--[\w-]+)\)$/)?.[1];
}

export function linkedKey(key: string, overrides: Variables): string | undefined {
  return key.startsWith('--p-') ? overrides[key]?.match(/^var\((--p-[\w-]+)\)$/)?.[1] : undefined;
}

export function mode(key: string, overrides: Variables): 'link' | 'direct' | 'auto' {
  return linkedKey(key, overrides) ? 'link' : overrides[key] ? 'direct' : 'auto';
}

export function labelMode(key: string, overrides: Variables): 'auto' | 'black' | 'white' {
  const value = overrides[key];
  return !value ? 'auto' : value.toLowerCase() === '#000000' ? 'black' : 'white';
}

export function ruleMix(value: string | undefined, tokenKeys: readonly string[], edit: ThemeEdit, declared: Variables): Mix | null {
  const alias = value?.match(/^var\((--[\w-]+)\)$/);
  if (alias) {
    const source = tokenKeys.includes(alias[1]) ? alias[1] : partDefault(alias[1], declared);
    return source ? { source, amount: 100, target: 'transparent' } : null;
  }
  const match = value?.match(/^color-mix\(in srgb,\s*var\((--[\w-]+)\)(?:\s+(\d+)%|\s+var\((--mix-[\w-]+)\))?,\s*(transparent|var\((--[\w-]+)\))(?:\s+(\d+)%|\s+var\((--mix-[\w-]+)\))?\)$/);
  if (!match) return null;
  const amount = (number: string, key: string) => key
    ? ratioAmount(key.slice(6) as RatioKey, edit, declared) : Number(number);
  return {
    source: match[1],
    amount: match[2] || match[3] ? amount(match[2], match[3]) : 100 - amount(match[6], match[7]),
    target: match[5] || 'transparent',
  };
}

// The screen formats these identities with existing translated token names.
export function sourceRule(key: string, tokenKeys: readonly string[], edit: ThemeEdit, declared: Variables): string | Mix | null {
  const seen = new Set([key]);
  let current = key;
  for (;;) {
    const alias = partDefault(current, declared);
    if (!alias) break;
    if (tokenKeys.includes(alias)) return alias;
    if (seen.has(alias)) break;
    seen.add(alias);
    current = alias;
  }
  return ruleMix(declared[current], tokenKeys, edit, declared);
}

export function followers(key: string, roleKeys: readonly string[], declared: Variables, overrides: Variables): string[] {
  const shared = !key.startsWith('--p-'), vars = { ...declared, ...overrides };
  const follows = (target: string, seen = new Set<string>()): boolean => {
    if (target === key) return true;
    if (seen.has(target)) return false;
    seen.add(target);
    return references(vars[target]).some(ref => follows(ref, seen));
  };
  return roleKeys.filter(target => target.startsWith('--p-') && target !== key
    && (shared ? !overrides[target] : linkedKey(target, overrides)) && follows(target));
}

export function paletteColors(rules: readonly ThemeRule[]): string[] {
  return [...new Set(rules.flatMap(rule => Object.values(rule.vars)).filter(value => /^#[\da-f]{6}$/i.test(value)))];
}
