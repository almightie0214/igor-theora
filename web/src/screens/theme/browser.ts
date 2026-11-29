import { normalizeSelector } from './calc/variables';
import type { ThemeRule } from './calc/variables';
import { sampledColor } from './calc/colors';

export function themeRules(): ThemeRule[] {
  const rules: ThemeRule[] = [];
  for (const sheet of Array.from(document.styleSheets)) {
    try {
      for (const rule of Array.from(sheet.cssRules)) {
        if (!(rule instanceof CSSStyleRule) || !/(?:\[data-palette|\[data-scheme|:root)/.test(rule.selectorText)) continue;
        const vars = Object.fromEntries(Array.from(rule.style)
          .filter(key => key.startsWith('--') || key === 'color-scheme')
          .map(key => [key, rule.style.getPropertyValue(key).trim()]));
        rules.push({ selector: normalizeSelector(rule.selectorText), vars });
      }
    } catch { /* Foreign sheets cannot supply palette values. */ }
  }
  return rules;
}
export function sampleColor(key: string): string | null {
  const probe = document.createElement('span');
  probe.hidden = true; probe.style.setProperty('color', `var(${key})`);
  document.body.append(probe);
  try { return sampledColor(getComputedStyle(probe).color); }
  finally { probe.remove(); }
}
