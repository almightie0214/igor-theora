import { expect, it } from 'vitest';

type ThemeColor = { r: number; g: number; b: number; a: number };
type Declarations = Record<string, string>;

const cssFiles = import.meta.glob<string>('./**/*.css', {
  query: '?raw',
  eager: true,
  import: 'default',
});

const statusStates = ['pending', 'ready', 'running', 'blocked', 'done', 'warn'] as const;
const baseSurfaces = ['--bg', '--bg-sub', '--bg-raised'] as const;
const surfaceOverlays = ['', '--bg-hover', '--bg-active', '--accent-soft'] as const;
const blockPattern = /(:root\s*,\s*\[data-palette\]|(?::root\s*,\s*)?\[data-(?:palette|scheme)=[\w-]+\])\s*\{([^{}]*)\}/g;

function parseDeclarations(body: string): Declarations {
  const values: Declarations = {};
  for (const declaration of body.split(';')) {
    const colon = declaration.indexOf(':');
    if (colon < 0) continue;
    values[declaration.slice(0, colon).trim()] = declaration.slice(colon + 1).trim();
  }
  return values;
}

function parseThemeRules(cssText: string) {
  const shared: Declarations = {};
  const schemes: Record<string, Declarations> = {};
  const themes: Record<string, Declarations> = {};
  for (const match of cssText.matchAll(blockPattern)) {
    const selector = match[1].replace(/\s+/g, '');
    const values = parseDeclarations(match[2]);
    if (selector === ':root,[data-palette]') {
      Object.assign(shared, values);
    } else if (selector.startsWith('[data-scheme=')) {
      const name = selector.slice('[data-scheme='.length, -1);
      schemes[name] = Object.assign(schemes[name] ?? {}, values);
    } else {
      const id = selector.split('[data-palette=')[1].slice(0, -1);
      themes[id] = Object.assign(themes[id] ?? {}, values);
    }
  }
  return { shared, schemes, themes };
}

function splitArguments(expr: string): string[] {
  const parts: string[] = [];
  let depth = 0;
  let start = 0;
  for (let i = 0; i < expr.length; i++) {
    const ch = expr[i];
    if (ch === '(') depth++;
    else if (ch === ')') depth--;
    else if (ch === ',' && depth === 0) {
      parts.push(expr.slice(start, i).trim());
      start = i + 1;
    }
  }
  parts.push(expr.slice(start).trim());
  return parts;
}

function parseNumber(raw: string): number {
  const trimmed = raw.trim();
  const n = Number(trimmed);
  if (trimmed === '' || !Number.isFinite(n)) {
    throw new Error(`invalid color number ${JSON.stringify(raw)}`);
  }
  return n;
}

function parseLiteral(expr: string): ThemeColor {
  if (expr === 'transparent') return { r: 0, g: 0, b: 0, a: 0 };
  if (expr.startsWith('#')) {
    let hex = expr.slice(1);
    if (hex.length === 3) {
      hex = hex[0] + hex[0] + hex[1] + hex[1] + hex[2] + hex[2];
    }
    if (!/^[0-9a-fA-F]{6}$/.test(hex)) {
      throw new Error(`invalid hex color ${JSON.stringify(expr)}`);
    }
    const n = Number.parseInt(hex, 16);
    return { r: (n >> 16) / 255, g: ((n >> 8) & 255) / 255, b: (n & 255) / 255, a: 1 };
  }
  if (expr.startsWith('rgba(') && expr.endsWith(')')) {
    const parts = splitArguments(expr.slice(5, -1));
    if (parts.length !== 4) throw new Error(`invalid rgba ${JSON.stringify(expr)}`);
    return {
      r: parseNumber(parts[0]) / 255,
      g: parseNumber(parts[1]) / 255,
      b: parseNumber(parts[2]) / 255,
      a: parseNumber(parts[3]),
    };
  }
  throw new Error(`unsupported color ${JSON.stringify(expr)}`);
}

function parseMixPart(values: Declarations, rawPart: string, trail: readonly string[]): [ThemeColor, number] {
  let part = rawPart;
  let weight = -1;
  const match = /^(.+)\s+(var\(--[\w-]+\)|[\d.]+%)$/.exec(part);
  if (match) {
    let expr = match[2];
    if (expr.startsWith('var(')) {
      expr = values[expr.slice(4, -1)] ?? '';
    }
    if (!expr.endsWith('%')) throw new Error(`invalid mix percentage ${JSON.stringify(part)}`);
    weight = parseNumber(expr.slice(0, -1)) / 100;
    if (weight < 0 || weight > 1) throw new Error(`mix percentage outside 0..100: ${part}`);
    part = match[1].trim();
  }
  return [resolveColor(values, part, trail), weight];
}

function resolveMixWeights(p: number, q: number, expr: string): [number, number] {
  if (p < 0 && q < 0) return [0.5, 0.5];
  if (p < 0) return [1 - q, q];
  if (q < 0) return [p, 1 - p];
  if (p + q === 0) throw new Error(`invalid mix weights ${JSON.stringify(expr)}`);
  return [p, q];
}

function resolveMix(values: Declarations, expr: string, trail: readonly string[]): ThemeColor {
  const parts = splitArguments(expr.slice(10, -1));
  if (parts.length !== 3 || parts[0] !== 'in srgb') {
    throw new Error(`unsupported mix ${JSON.stringify(expr)}`);
  }
  const [a, rawP] = parseMixPart(values, parts[1], trail);
  const [b, rawQ] = parseMixPart(values, parts[2], trail);
  const [wp, wq] = resolveMixWeights(rawP, rawQ, expr);
  if (wp < 0 || wq < 0 || wp + wq === 0) {
    throw new Error(`invalid mix weights ${JSON.stringify(expr)}`);
  }
  // CSS mixes premultiplied sRGB channels; transparent must not darken the ink.
  const sum = wp + wq;
  const p = wp / sum;
  const q = wq / sum;
  const alpha = a.a * p + b.a * q;
  if (alpha === 0) return { r: 0, g: 0, b: 0, a: 0 };
  return {
    r: (a.r * a.a * p + b.r * b.a * q) / alpha,
    g: (a.g * a.a * p + b.g * b.a * q) / alpha,
    b: (a.b * a.a * p + b.b * b.a * q) / alpha,
    a: alpha * Math.min(sum, 1),
  };
}

function resolveColor(values: Declarations, rawExpr: string, trail: readonly string[] = []): ThemeColor {
  const expr = rawExpr.trim();
  if (expr.startsWith('var(') && expr.endsWith(')')) {
    const name = expr.slice(4, -1);
    if (trail.includes(name)) throw new Error(`cyclic color: ${trail.join(' -> ')} -> ${name}`);
    if (!(name in values)) throw new Error(`missing color ${name}`);
    return resolveColor(values, values[name], [...trail, name]);
  }
  if (expr.startsWith('color-mix(') && expr.endsWith(')')) {
    return resolveMix(values, expr, trail);
  }
  return parseLiteral(expr);
}

function over(ink: ThemeColor, base: ThemeColor): ThemeColor {
  const alpha = ink.a + base.a * (1 - ink.a);
  if (alpha === 0) return { r: 0, g: 0, b: 0, a: 0 };
  return {
    r: (ink.r * ink.a + base.r * base.a * (1 - ink.a)) / alpha,
    g: (ink.g * ink.a + base.g * base.a * (1 - ink.a)) / alpha,
    b: (ink.b * ink.a + base.b * base.a * (1 - ink.a)) / alpha,
    a: alpha,
  };
}

function luminance(c: ThemeColor): number {
  const channel = (v: number) => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
  return 0.2126 * channel(c.r) + 0.7152 * channel(c.g) + 0.0722 * channel(c.b);
}

function contrastRatio(a: ThemeColor, b: ThemeColor): number {
  const x = luminance(a);
  const y = luminance(b);
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
}

function assertContrast(values: Declarations, ink: string, surface: ThemeColor, label: string, minimum: number, errors: string[]) {
  const ratio = contrastRatio(over(resolveColor(values, `var(${ink})`), surface), surface);
  if (ratio < minimum) {
    errors.push(`${ink} on ${label}: ${ratio.toFixed(9)} < ${minimum.toFixed(1)}`);
  }
}

const solidFills: readonly [string, string][] = [
  ['--accent-fill', '--on-accent'], ['--danger-fill', '--on-danger'], ['--info-fill', '--on-info-fill'],
];

function checkBaseSurfaceContrast(values: Declarations, base: string, errors: string[]) {
  const surface = resolveColor(values, `var(${base})`);
  if (surface.a !== 1) throw new Error(`${base} must be opaque`);
  for (const ink of ['--muted', '--danger-text', '--add-text', '--del-text']) {
    assertContrast(values, ink, surface, base, 4.5, errors);
  }
  assertContrast(values, '--line-strong', surface, base, 3, errors);
  for (const state of statusStates) {
    assertContrast(values, `--${state}-icon`, surface, base, 3, errors);
    // Resolve each status background too, including those without a contrast bound.
    resolveColor(values, `var(--${state}-bg)`);
  }
  for (const overlay of surfaceOverlays) {
    const face = overlay ? over(resolveColor(values, `var(${overlay})`), surface) : surface;
    const label = overlay ? `${overlay} over ${base}` : base;
    for (const ink of ['--text', '--text-sub', '--accent-text']) {
      assertContrast(values, ink, face, label, 4.5, errors);
    }
    assertContrast(values, '--accent-ring', face, label, 3, errors);
  }
}

function checkThemeContrast(values: Declarations, errors: string[]) {
  for (const base of baseSurfaces) {
    checkBaseSurfaceContrast(values, base, errors);
  }
  for (const ink of ['--text', '--text-sub', '--muted']) {
    assertContrast(values, ink, resolveColor(values, 'var(--bg-group)'), '--bg-group', 4.5, errors);
  }
  for (const [fill, ink] of solidFills) {
    assertContrast(values, ink, resolveColor(values, `var(${fill})`), fill, 4.5, errors);
  }
  const faces = [
    { face: resolveColor(values, 'var(--bg)'), label: '--bg' },
    { face: resolveColor(values, 'var(--bg-sub)'), label: '--bg-sub' },
    { face: over(resolveColor(values, 'var(--accent-soft)'), resolveColor(values, 'var(--bg)')), label: '--accent-soft over --bg' },
  ];
  for (const badge of faces) {
    for (const state of statusStates) {
      const bg = over(resolveColor(values, `var(--${state}-bg)`), badge.face);
      assertContrast(values, `--${state}-label`, bg, `${state} badge on ${badge.label}`, 4.5, errors);
    }
  }
}

function matchesPartFace(label: string, overlay: string): boolean {
  if (overlay === 'active') return label.endsWith('--bg-active');
  return overlay === 'all' || label === '--bg-sub' || (overlay === '' && label === '--bg');
}

const partRows = [
  { parts: 'link-text nav-on-text tab-on-text tab-accent-text until-text priority-on-text menu-on-text chat-on-text label-on-text quota-account-on-text', overlay: 'all', minimum: 4.5 },
  { parts: 'segment-on-text', overlay: 'active', minimum: 4.5 },
  { parts: 'danger-text-text halt-text diff-add-text diff-del-text quota-reset-text log-ok-text log-error-text', overlay: '', minimum: 4.5 },
  { parts: 'table-head-meta-text', overlay: 'sub', minimum: 4.5 },
  { parts: 'input-line', overlay: '', minimum: 3 },
  { parts: 'selected-row-line nav-on-line chat-on-line quota-account-on-line graph-selected-line folder-on-line', overlay: 'all', minimum: 3 },
  { parts: 'state-icon-pending-icon state-icon-ready-icon state-icon-running-icon state-icon-blocked-icon state-icon-done-icon state-icon-warn-icon', overlay: '', minimum: 3 },
] as const;

function buildSurfaceFaces(values: Declarations): Record<string, ThemeColor> {
  const faces: Record<string, ThemeColor> = {};
  for (const base of baseSurfaces) {
    for (const overlay of surfaceOverlays) {
      const surface = resolveColor(values, `var(${base})`);
      faces[base + overlay] = overlay ? over(resolveColor(values, `var(${overlay})`), surface) : surface;
    }
  }
  return faces;
}

function checkThemePartContrast(values: Declarations, errors: string[]) {
  const faces = buildSurfaceFaces(values);
  for (const row of partRows) {
    for (const part of row.parts.split(' ')) {
      for (const [label, face] of Object.entries(faces)) {
        if (matchesPartFace(label, row.overlay)) {
          assertContrast(values, `--p-${part}`, face, label, row.minimum, errors);
        }
      }
    }
  }
  for (const part of ['primary', 'danger', 'popover', 'dialog', 'toast', 'segment-on', 'graph-node']) {
    const bg = `--p-${part}-bg`;
    assertContrast(values, `--p-${part}-text`, resolveColor(values, `var(${bg})`), bg, 4.5, errors);
  }
  for (const state of statusStates) {
    const bg = `--p-badge-${state}-bg`;
    const ink = `--p-badge-${state}-text`;
    for (const label of ['--bg', '--bg-sub', '--bg--accent-soft']) {
      assertContrast(values, ink, over(resolveColor(values, `var(${bg})`), faces[label]), `${bg} over ${label}`, 4.5, errors);
    }
  }
}

const astryxColorTokenPattern = /^--(color-[\w-]+|focus-outline-color)$/;
const astryxStatuses = ['info', 'success', 'warning', 'error'] as const;
const astryxBaseSurfaces = ['--color-background-surface', '--color-background-body'] as const;
const astryxOverlaySurfaces = ['', '--color-overlay-hover', '--color-overlay-pressed', '--color-neutral', '--color-accent-muted'] as const;
const astryxSolidPairs: readonly [string, string][] = [
  ['--color-on-accent', '--color-accent'],
  ['--color-on-info', '--color-info'],
  ['--color-on-success', '--color-success'],
  ['--color-on-warning', '--color-warning'],
  ['--color-on-error', '--color-error'],
];
const astryxSurfaceAccentIndicators = [
  {
    selector: '.astryx-tab-indicator[data-selected="selected"]',
    surfaces: astryxBaseSurfaces,
    overlays: ['', '--color-overlay-hover'] as const,
  },
  {
    selector: '.astryx-status-dot[data-variant="accent"]',
    surfaces: astryxBaseSurfaces,
    overlays: [''] as const,
  },
] as const;

type AstryxBindings = {
  readonly base: Declarations;
  readonly overrides: Readonly<Record<string, Declarations>>;
};

function stripAtBlocks(cssText: string): string {
  const noComments = cssText.replace(/\/\*[\s\S]*?\*\//g, '').replace(/@layer[^{;]+;/g, '');
  let out = '';
  for (let i = 0; i < noComments.length; i++) {
    if (noComments[i] === '@') {
      const open = noComments.indexOf('{', i);
      if (open < 0) break;
      let depth = 1;
      let j = open + 1;
      while (j < noComments.length && depth > 0) {
        if (noComments[j] === '{') depth++;
        else if (noComments[j] === '}') depth--;
        j++;
      }
      i = j - 1;
      continue;
    }
    out += noComments[i];
  }
  return out;
}

function normalizeSelector(selector: string): string {
  return selector.trim().replace(/\s+/g, ' ');
}

function parseAstryxBindings(cssText: string): AstryxBindings {
  const topLevel = stripAtBlocks(cssText);
  const base: Declarations = {};
  const overrides: Record<string, Declarations> = {};
  let foundBase = false;
  for (const match of topLevel.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
    const selectors = match[1].split(',').map(normalizeSelector).filter(Boolean);
    const decls = parseDeclarations(match[2]);
    if (selectors.length === 3 && selectors[0] === ':root' && selectors[1] === '[data-palette]' && selectors[2] === '[data-astryx-theme]') {
      Object.assign(base, decls);
      foundBase = true;
      continue;
    }
    for (const selector of selectors) {
      overrides[selector] = Object.assign(overrides[selector] ?? {}, decls);
    }
  }
  if (!foundBase) throw new Error('missing :root, [data-palette], [data-astryx-theme] block in astryx-tokens.css');
  return { base, overrides };
}

function assertAstryxMappedToTheora(theoraValues: Declarations, astryxTokens: Declarations, baseTokens: Declarations = astryxTokens) {
  const colorEntries = Object.entries(astryxTokens).filter(([key]) => astryxColorTokenPattern.test(key));
  const combined: Declarations = { ...theoraValues, ...baseTokens, ...astryxTokens };
  for (const [key, raw] of colorEntries) {
    if (!/^var\(--[\w-]+\)$/.test(raw)) {
      throw new Error(`Astryx token ${key} must resolve through a Theora variable, got ${JSON.stringify(raw)}`);
    }
    const target = raw.slice(4, -1);
    if (!(target in theoraValues) && !(target in baseTokens) && !(target in astryxTokens)) {
      throw new Error(`Astryx token ${key} references missing variable ${target}`);
    }
    resolveColor(combined, `var(${key})`);
  }
}

function checkAstryxBaseSurface(values: Declarations, base: string, errors: string[]) {
  const surface = resolveColor(values, `var(${base})`);
  if (surface.a !== 1) throw new Error(`${base} must be opaque`);
  for (const ink of ['--color-text-disabled', '--color-text-error', '--color-text-success', '--color-text-info', '--color-text-warning']) {
    assertContrast(values, ink, surface, base, 4.5, errors);
  }
  for (const edge of [
    '--color-border-emphasized',
    '--color-icon-info', '--color-icon-success', '--color-icon-warning', '--color-icon-error',
    '--color-border-info', '--color-border-success', '--color-border-warning', '--color-border-error',
  ]) {
    assertContrast(values, edge, surface, base, 3, errors);
  }
  const grayBg = over(resolveColor(values, 'var(--color-background-gray)'), surface);
  assertContrast(values, '--color-text-gray', grayBg, `--color-background-gray over ${base}`, 4.5, errors);
  for (const status of astryxStatuses) {
    const mutedBg = over(resolveColor(values, `var(--color-${status}-muted)`), surface);
    assertContrast(values, `--color-on-${status}-muted`, mutedBg, `--color-${status}-muted over ${base}`, 4.5, errors);
  }
  for (const overlay of astryxOverlaySurfaces) {
    const face = overlay ? over(resolveColor(values, `var(${overlay})`), surface) : surface;
    const label = overlay ? `${overlay} over ${base}` : base;
    for (const ink of ['--color-text-primary', '--color-text-secondary', '--color-text-accent']) {
      assertContrast(values, ink, face, label, 4.5, errors);
    }
    assertContrast(values, '--focus-outline-color', face, label, 3, errors);
  }
}

function checkAstryxSurfaceAccentIndicators(values: Declarations, bindings: AstryxBindings, errors: string[]) {
  for (const indicator of astryxSurfaceAccentIndicators) {
    const effective: Declarations = { ...values, ...(bindings.overrides[indicator.selector] ?? {}) };
    const inkExpr = effective['background-color'] ?? 'var(--color-accent)';
    const inkColor = resolveColor(effective, inkExpr);
    for (const base of indicator.surfaces) {
      const surface = resolveColor(effective, `var(${base})`);
      for (const overlay of indicator.overlays) {
        const face = overlay ? over(resolveColor(effective, `var(${overlay})`), surface) : surface;
        const label = overlay ? `${overlay} over ${base}` : base;
        const ratio = contrastRatio(over(inkColor, face), face);
        if (ratio < 3) {
          errors.push(`${indicator.selector} (${inkExpr}) on ${label}: ${ratio.toFixed(9)} < 3.0`);
        }
      }
    }
  }
}

function checkAstryxContrast(theoraValues: Declarations, bindings: AstryxBindings, errors: string[]) {
  const astryxTokens = bindings.base;
  expect(Object.keys(astryxTokens).filter(key => astryxColorTokenPattern.test(key)).length).toBeGreaterThan(0);
  assertAstryxMappedToTheora(theoraValues, astryxTokens);
  for (const override of Object.values(bindings.overrides)) {
    assertAstryxMappedToTheora(theoraValues, override, astryxTokens);
  }
  const values: Declarations = { ...theoraValues, ...astryxTokens };
  for (const base of astryxBaseSurfaces) {
    checkAstryxBaseSurface(values, base, errors);
  }
  checkAstryxSurfaceAccentIndicators(values, bindings, errors);
  for (const surfaceToken of ['--color-background-card', '--color-background-popover', '--color-background-muted']) {
    const surface = resolveColor(values, `var(${surfaceToken})`);
    for (const ink of ['--color-text-primary', '--color-text-secondary', '--color-text-disabled']) {
      assertContrast(values, ink, surface, surfaceToken, 4.5, errors);
    }
  }
  for (const [ink, fill] of astryxSolidPairs) {
    assertContrast(values, ink, resolveColor(values, `var(${fill})`), fill, 4.5, errors);
  }
}

const cssKeys = Object.keys(cssFiles).sort();
const combinedCSS = cssKeys.map(key => cssFiles[key]).join('\n');
const parsed = parseThemeRules(combinedCSS);
const astryxBindings = parseAstryxBindings(cssFiles['./styles/astryx-tokens.css'] ?? '');

// OKLab lightness (0 black – 100 white) and chroma; surface steps are judged perceptually, not by WCAG ratio.
function oklab(c: ThemeColor): { l: number; chroma: number; hue: number } {
  const linear = (v: number) => (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
  const r = linear(c.r), g = linear(c.g), b = linear(c.b);
  const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b);
  const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b);
  const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b);
  const labA = 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s;
  const labB = 0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s;
  return {
    l: 100 * (0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s),
    chroma: Math.hypot(labA, labB),
    hue: (Math.atan2(labB, labA) * 180 / Math.PI + 360) % 360,
  };
}

const surfaceBounds = {
  light: { base: [91, 100], raisedStep: [0, 6], subStep: [-6, -2], line: [1.15, 1.5], baseChroma: 0.03 },
  dark: { base: [0, 24], raisedStep: [3, 7], subStep: [-100, 100], line: [1.25, 1.8], baseChroma: 1 },
} as const;

function assertRange(value: number, [low, high]: readonly [number, number], label: string, errors: string[]) {
  // Half a hex step of slack: the bounds are written to one decimal.
  if (value < low - 0.05 || value > high + 0.05) errors.push(`${label}: ${value.toFixed(2)} outside ${low}..${high}`);
}

function checkSurfaceLadder(values: Declarations, scheme: 'light' | 'dark', errors: string[]) {
  const bounds = surfaceBounds[scheme];
  const base = oklab(resolveColor(values, 'var(--bg)'));
  assertRange(base.l, bounds.base, '--bg lightness', errors);
  assertRange(base.chroma, [0, bounds.baseChroma], '--bg chroma', errors);
  assertRange(oklab(resolveColor(values, 'var(--bg-raised)')).l - base.l, bounds.raisedStep, '--bg-raised minus --bg', errors);
  assertRange(oklab(resolveColor(values, 'var(--bg-sub)')).l - base.l, bounds.subStep, '--bg-sub minus --bg', errors);
  for (const name of baseSurfaces) {
    const surface = resolveColor(values, `var(${name})`);
    assertRange(contrastRatio(over(resolveColor(values, 'var(--line)'), surface), surface), bounds.line, `--line on ${name}`, errors);
  }
  const text = contrastRatio(resolveColor(values, 'var(--text)'), resolveColor(values, 'var(--bg)'));
  if (text < 12) errors.push(`--text on --bg: ${text.toFixed(2)} < 12`);
}

// A saturated fill of middle lightness takes white text; dark text belongs on light fills only.
// The button fill shares the accent hue, and on light themes it is not a glowing near-white colour.
function checkSolidFills(values: Declarations, scheme: 'light' | 'dark', errors: string[]) {
  for (const [fillName, inkName] of solidFills) {
    const fill = oklab(resolveColor(values, `var(${fillName})`));
    const ink = oklab(resolveColor(values, `var(${inkName})`));
    if (fill.chroma >= 0.09 && fill.l < 72 && ink.l < 50) {
      errors.push(`${inkName} is dark on ${fillName} of lightness ${fill.l.toFixed(1)}`);
    }
    if (fill.l >= 78 && ink.l > 85) errors.push(`${inkName} is light on ${fillName} of lightness ${fill.l.toFixed(1)}`);
  }
  const fill = oklab(resolveColor(values, 'var(--accent-fill)'));
  const accent = oklab(resolveColor(values, 'var(--accent-text)'));
  const gap = Math.abs(fill.hue - accent.hue) % 360;
  if (fill.chroma >= 0.06 && accent.chroma >= 0.06 && Math.min(gap, 360 - gap) > 40) {
    errors.push(`--accent-fill hue ${fill.hue.toFixed(0)} differs from --accent-text hue ${accent.hue.toFixed(0)}`);
  }
  if (scheme === 'light' && fill.chroma >= 0.09 && fill.l > 78.5) {
    errors.push(`--accent-fill lightness ${fill.l.toFixed(1)} is above 78 on a light theme`);
  }
}

it('loads web CSS sources and parses all 24 themes, shared declarations, 2 schemes and Astryx bindings', () => {
  expect(cssKeys.length).toBeGreaterThan(0);
  expect(cssFiles['./styles/tokens.css']?.length ?? 0).toBeGreaterThan(0);
  expect(cssFiles['./styles/astryx-tokens.css']?.length ?? 0).toBeGreaterThan(0);
  expect(Object.keys(parsed.themes)).toHaveLength(24);
  expect(Object.keys(parsed.shared).length).toBeGreaterThan(0);
  expect(Object.keys(parsed.schemes)).toHaveLength(2);
  expect(Object.keys(astryxBindings.base).length).toBeGreaterThan(0);
  for (const indicator of astryxSurfaceAccentIndicators) {
    expect(astryxBindings.overrides[indicator.selector]).toBeDefined();
  }
});

it.each(Object.entries(parsed.themes))('theme %s satisfies WCAG contrast bounds', (_id, theme) => {
  const scheme = parsed.schemes[theme['color-scheme']];
  expect(scheme, `unknown color-scheme ${JSON.stringify(theme['color-scheme'])}`).toBeDefined();
  const values: Declarations = { ...parsed.shared, ...scheme, ...theme };
  const errors: string[] = [];
  checkThemeContrast(values, errors);
  checkThemePartContrast(values, errors);
  checkAstryxContrast(values, astryxBindings, errors);
  expect(errors).toEqual([]);
});

it.each(Object.entries(parsed.themes))('theme %s keeps the surface order, step sizes and weak line contrast', (_id, theme) => {
  const scheme = theme['color-scheme'] === 'dark' ? 'dark' : 'light';
  const values: Declarations = { ...parsed.shared, ...parsed.schemes[scheme], ...theme };
  const errors: string[] = [];
  checkSurfaceLadder(values, scheme, errors);
  checkSolidFills(values, scheme, errors);
  expect(errors).toEqual([]);
});

it('fails the fill checks for dark text on a strong fill, a second accent hue and a glowing light-theme fill', () => {
  const lightValues: Declarations = { ...parsed.shared, ...parsed.schemes.light, ...parsed.themes.lavender };
  const darkInk: string[] = [];
  checkSolidFills({ ...lightValues, '--accent-fill': '#2f9e5e', '--on-accent': '#111111' }, 'light', darkInk);
  expect(darkInk.some(msg => msg.startsWith('--on-accent is dark on --accent-fill'))).toBe(true);
  const lime: string[] = [];
  checkSolidFills({ ...lightValues, '--accent-fill': '#c1ff00', '--on-accent': '#000000' }, 'light', lime);
  expect(lime.some(msg => msg.startsWith('--accent-fill hue'))).toBe(true);
  expect(lime.some(msg => msg.includes('above 78 on a light theme'))).toBe(true);
});

it('fails the surface checks when the raised surface drops below the page or the line fades', () => {
  const lightValues: Declarations = { ...parsed.shared, ...parsed.schemes.light, ...parsed.themes.lavender };
  const sunken: string[] = [];
  checkSurfaceLadder({ ...lightValues, '--bg-raised': '#e5e6ef' }, 'light', sunken);
  expect(sunken.some(msg => msg.startsWith('--bg-raised minus --bg'))).toBe(true);
  const brightSide: string[] = [];
  checkSurfaceLadder({ ...lightValues, '--bg-sub': '#ffffff' }, 'light', brightSide);
  expect(brightSide.some(msg => msg.startsWith('--bg-sub minus --bg'))).toBe(true);
  const faint: string[] = [];
  checkSurfaceLadder({ ...lightValues, '--mix-line': '3%' }, 'light', faint);
  expect(faint.some(msg => msg.startsWith('--line on --bg'))).toBe(true);
});

it('fails Astryx contrast checks when a status fill, muted pair, surface accent indicator, or Theora reference breaks', () => {
  const lightValues: Declarations = { ...parsed.shared, ...parsed.schemes.light, ...parsed.themes.light };
  const badSolid: string[] = [];
  checkAstryxContrast({ ...lightValues, '--done': '#102010' }, astryxBindings, badSolid);
  expect(badSolid.some(msg => msg.includes('--color-on-success on --color-success'))).toBe(true);

  const badMuted: string[] = [];
  checkAstryxContrast({ ...lightValues, '--blocked-label': '#cccccc' }, astryxBindings, badMuted);
  expect(badMuted.some(msg => msg.includes('--color-on-error-muted on --color-error-muted'))).toBe(true);

  const weakAccentValues: Declarations = { ...parsed.shared, ...parsed.schemes.light, ...parsed.themes.newsprint };
  const missingIndicatorOverride: string[] = [];
  checkAstryxContrast(weakAccentValues, { base: astryxBindings.base, overrides: {} }, missingIndicatorOverride);
  expect(missingIndicatorOverride.some(msg => msg.includes('.astryx-tab-indicator[data-selected="selected"]'))).toBe(true);
  expect(missingIndicatorOverride.some(msg => msg.includes('.astryx-status-dot[data-variant="accent"]'))).toBe(true);

  expect(() => checkAstryxContrast(lightValues, {
    base: { ...astryxBindings.base, '--color-info': 'var(--missing-theora)' },
    overrides: astryxBindings.overrides,
  }, [])).toThrow(/missing variable --missing-theora/);
});

it('evaluates color-mix channels independently of palettes and rejects invalid references', () => {
  const rows: { expr: string; want: ThemeColor }[] = [
    { expr: 'color-mix(in srgb, #ff0000 25%, #0000ff)', want: { r: 0.25, g: 0, b: 0.75, a: 1 } },
    { expr: 'color-mix(in srgb, #ff0000, #0000ff 25%)', want: { r: 0.75, g: 0, b: 0.25, a: 1 } },
    { expr: 'color-mix(in srgb, rgba(255,0,0,.5) 50%, transparent)', want: { r: 1, g: 0, b: 0, a: 0.25 } },
  ];
  for (const row of rows) {
    const got = resolveColor({}, row.expr);
    const diff = Math.abs(got.r - row.want.r) + Math.abs(got.g - row.want.g)
      + Math.abs(got.b - row.want.b) + Math.abs(got.a - row.want.a);
    expect(diff, `${row.expr} = ${JSON.stringify(got)}`).toBeLessThanOrEqual(1e-12);
  }
  expect(() => resolveColor({ '--a': 'var(--b)', '--b': 'var(--a)' }, 'var(--a)')).toThrow(/cyclic/);
  expect(() => resolveColor({}, 'var(--missing)')).toThrow(/missing/);
});
