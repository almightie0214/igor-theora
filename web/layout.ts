export function panelWidth(preference: number, viewport: number, sidebar: number) {
  return Math.max(360, Math.min(760, viewport - sidebar - 400, preference))
}

export function readPreference(key: string) {
  try { return localStorage.getItem(key) } catch { return null }
}

export function savePreference(key: string, value: string) {
  try { localStorage.setItem(key, value) } catch { /* Keep the setting for this visit. */ }
}
