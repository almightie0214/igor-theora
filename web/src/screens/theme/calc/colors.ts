// Pure color calculations from cmd/theora/console/theme.js. CSS owns derived colors.
export type HSV = { h: number; s: number; v: number };

export function hsvOf(hex: string): HSV {
  const [r, g, b] = [1, 3, 5].map(at => Number.parseInt(hex.slice(at, at + 2), 16) / 255);
  const max = Math.max(r, g, b), span = max - Math.min(r, g, b);
  const h = span === 0 ? 0 : max === r ? 60 * ((g - b) / span)
    : max === g ? 60 * ((b - r) / span) + 120 : 60 * ((r - g) / span) + 240;
  return { h: (h + 360) % 360, s: max === 0 ? 0 : span / max, v: max };
}

export function hexOf({ h, s, v }: HSV): string {
  const channel = (n: number) => {
    const k = (n + h / 60) % 6, amount = Math.max(0, Math.min(k, 4 - k, 1));
    return Math.round(255 * (v - v * s * amount)).toString(16).padStart(2, '0');
  };
  return '#' + channel(5) + channel(3) + channel(1);
}

// The caller samples with getComputedStyle; importing a color keeps its alpha.
export function sampledColor(color: string): string | null {
  const match = color.match(/^(rgba?|color)\((.*?)\)$/);
  if (!match) return null;
  const srgb = match[1] === 'color';
  if (srgb && !match[2].startsWith('srgb ')) return null;
  const values = (srgb ? match[2].slice(5) : match[2]).trim().split(/[\s,\/]+/).map(Number);
  if (![3, 4].includes(values.length) || !values.every(Number.isFinite)) return null;
  const clamp = (value: number) => Math.max(0, Math.min(1, value));
  const alpha = clamp(values[3] ?? 1);
  const hex = '#' + values.slice(0, 3).map(value => Math.round(clamp(value / (srgb ? 1 : 255)) * 255)
    .toString(16).padStart(2, '0')).join('');
  return alpha === 1 ? hex : `color-mix(in srgb, ${hex} ${alpha * 100}%, transparent)`;
}
