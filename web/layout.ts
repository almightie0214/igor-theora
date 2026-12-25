export const panelMin = 360, mainMin = 400

/** What stays for the conversation beside the panel and the sidebar, or for the two that stand beside each other. */
export const roomFor = (pair: boolean) => pair ? 2 * mainMin : mainMin
/** Whether two conversations fit beside each other once the panel is as narrow as it gets and the sidebar is out of the way. */
export const pairFits = (viewport: number, panel: boolean) => viewport - (panel ? panelMin : 0) >= roomFor(true)

export function panelWidth(preference: number, viewport: number, sidebar: number, room: number) {
  return Math.max(panelMin, Math.min(760, viewport - sidebar - room, preference))
}

export const sideMin = 220, sideMax = 440
export const sideClamp = (width: number) => Math.max(sideMin, Math.min(sideMax, width))

export function readPreference(key: string) {
  try { return localStorage.getItem(key) } catch { return null }
}

export function savePreference(key: string, value: string) {
  try { localStorage.setItem(key, value) } catch { /* Keep the setting for this visit. */ }
}

export function dropPreference(key: string) {
  try { localStorage.removeItem(key) } catch { /* It was not kept. */ }
}
