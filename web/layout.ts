export const panelMin = 360, mainMin = 400

export function panelWidth(preference: number, viewport: number, sidebar: number) {
  return Math.max(panelMin, Math.min(760, viewport - sidebar - mainMin, preference))
}

export const sideMin = 220, sideMax = 440
export const sideClamp = (width: number) => Math.max(sideMin, Math.min(sideMax, width))

export function readPreference(key: string) {
  try { return localStorage.getItem(key) } catch { return null }
}

export function savePreference(key: string, value: string) {
  try { localStorage.setItem(key, value) } catch { /* Keep the setting for this visit. */ }
}
