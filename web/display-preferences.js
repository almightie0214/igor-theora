// This allowlist is exclusively presentation state, never owner/session data.
export const displayKey = 'theora.display';
export const displayDefaults = Object.freeze({ leftWidth: 210, rightWidth: 328,
  leftCollapsed: false, rightCollapsed: false, theme: 'paper', mode: 'graph' });
const themeNames = ['paper', 'slate', 'midnight', 'graphite', 'forest', 'sand', 'rose', 'lavender', 'ocean', 'contrast'];

function sanitize(value) {
  const result = { ...displayDefaults };
  if (!value || typeof value !== 'object') return result;
  for (const [key, min, max] of [['leftWidth', 180, 360], ['rightWidth', 280, 560]]) {
    if (Number.isFinite(value[key])) result[key] = Math.round(Math.max(min, Math.min(max, value[key])));
  }
  for (const key of ['leftCollapsed', 'rightCollapsed']) {
    if (typeof value[key] === 'boolean') result[key] = value[key];
  }
  if (themeNames.includes(value.theme)) result.theme = value.theme;
  if (['list', 'graph'].includes(value.mode)) result.mode = value.mode;
  return result;
}

export function readDisplayPreferences() {
  try { return sanitize(JSON.parse(localStorage.getItem(displayKey))); }
  catch { return { ...displayDefaults }; }
}

export function saveDisplayPreferences(change) {
  const next = sanitize({ ...readDisplayPreferences(), ...change });
  try { localStorage.setItem(displayKey, JSON.stringify(next)); } catch { /* Storage can be disabled. */ }
  return next;
}
