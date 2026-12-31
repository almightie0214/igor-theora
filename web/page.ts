import { useSyncExternalStore } from 'react'
import { request } from './api'
import { afterLogin, LoginRefused } from './login'
import { readOver, readScreen } from './route'
import { addressOf, blank, go, inUse, isLayout, lookOf, narrow, rename, shownTab, shut, type Layout, type Look } from './tabs'
import { toastFailure } from './Toast'

// A successful load ends the login page's single automatic reload for this history entry.
if (history.state?.checkedLogin) {
  const {checkedLogin, ...rest} = history.state
  history.replaceState(Object.keys(rest).length ? rest : null, '')
}

// The window: its layout once that is known, what lies over it, and the place in the conversation the address names.
interface Page { layout?: Layout; now: boolean; schedules: boolean; settings?: ReturnType<typeof readOver>['settings']; hash: string }
const here = () => location.pathname + location.search
const covered = () => { const {now, settings} = readOver(); return now || !!settings }
/** Whether the page wrote the entry of the visited pages that is open, and not the person or the app. */
const own = () => !!history.state && 'panel' in history.state

/** What this window finds after a reload: its tabs, and as which kind of window it keeps them on the server, empty when it does not. */
interface Kept { layout: Layout; screen: 'wide' | 'phone' | '' }
const key = 'theora.layout'
const kept = JSON.parse(sessionStorage.getItem(key) ?? 'null') as Kept | null
const reloaded = isLayout(kept?.layout)
// A wide window opened at one address is for a look at that alone, and does not take the place of the tabs of another.
const alone = !reloaded && !covered() && location.pathname !== '/' && !history.state
const screen = reloaded ? kept!.screen : narrow() ? 'phone' : alone ? '' : 'wide'
/** Where the tabs are read that a window of this kind was last left with, empty when this one starts without them. */
export const leftAt = reloaded || alone ? '' : '/api/layouts/' + screen

let page: Page = {...readOver(), hash: location.hash, layout: alone ? go(blank, here(), lookOf(here())) : undefined}
const listeners = new Set<() => void>()
const subscribe = (listener: () => void) => { listeners.add(listener); return () => { listeners.delete(listener) } }
export const readPage = () => page
export const usePage = () => useSyncExternalStore(subscribe, readPage)
/** The last twelve sides the person used, the latest first, as long as this page lives. */
let recent: string[] = []
export const readRecent = () => recent
/** Reads the address again after it changed. */
export function look(layout = page.layout) {
  page = {...readOver(), hash: location.hash, layout}
  if (layout && !covered()) recent = [inUse(layout), ...recent.filter(side => side !== inUse(layout))].slice(0, 12)
  listeners.forEach(listener => listener())
}

// What the server has, as far as this window knows, and the save that waits for the person to stop going from one to another.
let saved = '', waiting = 0
async function save(retry = true) {
  clearTimeout(waiting)
  waiting = 0
  const body = JSON.stringify(page.layout)
  if (!page.layout || body === saved) return
  try {
    await request('/api/layouts/' + screen, page.layout, undefined, 'PUT', true)
    saved = body
  } catch (err) {
    if (!retry || !(err instanceof LoginRefused)) return toastFailure(err)
    await afterLogin()
    if (JSON.stringify(page.layout) === body) void save(false)
  }
}
document.addEventListener('visibilitychange', () => { if (document.hidden && waiting) save() })

function show(layout: Layout, hash: string, replace: boolean) {
  const {open, at = '', card} = shownTab(layout).panel ?? {}
  const url = addressOf(layout) + hash, state: {panel: Look | null} = {panel: open === undefined && !card ? null : {open, at, card}}
  if (here() + location.hash !== url || JSON.stringify(history.state) !== JSON.stringify(state)) history[replace ? 'replaceState' : 'pushState'](state, '', url)
  put(layout)
}
function put(layout: Layout) {
  sessionStorage.setItem(key, JSON.stringify({layout, screen} satisfies Kept))
  if (screen) {
    clearTimeout(waiting)
    waiting = window.setTimeout(save, 1000)
  }
  look(layout)
}
/** The person moved. */
export const visit = (layout: Layout, hash = '', replace = false) => show(layout, hash, replace)
/** Something changed without the person having gone anywhere. */
export function settle(layout: Layout) {
  if (covered()) put(layout)
  else show(layout, page.layout && inUse(page.layout) === inUse(layout) ? location.hash : '', true)
}
export function renamed(from: string, to: string) {
  if (from === to || !page.layout) return
  recent = recent.filter(side => side !== to).map(side => side === from ? to : side)
  settle(rename(page.layout, from, to))
}
/** Opens the overview or the settings over the tabs. */
export function cover(path: string) {
  if (location.pathname + location.hash !== path) history.pushState({panel: null}, '', path)
  look()
}
/** The line of the settings that the address names has been shown, so naming it again shows it again. */
export function arrived() {
  history.replaceState(history.state, '', location.pathname)
  look()
}

// The window finds these tabs again after a reload, and the address is one it can go back to.
if (page.layout) settle(page.layout)

/** What was open in the panels that this window found, and not asked for by an address. */
export let found: string[] = []

/** What the window goes back to, with the panel closed when what it showed is gone. */
export const barring = (look: Look, gone: (address: string) => boolean): Partial<Look> => gone(look.at) ? {open: false} : look

/** Shows what this window or the last of its kind showed, without what is gone, and then the address the person asked for. */
export function begin(exists: (address: string) => boolean, last?: unknown) {
  const from = reloaded ? kept!.layout : last, fits = isLayout(from), panel = history.state?.panel as Look | null | undefined
  // A new conversation without words is an empty one, not one that is gone.
  const gone = (address: string) => !readScreen(address).start && !exists(address)
  let layout = fits ? shut(from, gone).layout : blank
  found = layout.tabs.flatMap(tab => tab.panel?.items ?? [])
  if (!covered() && here() !== '/' && (!own() || !gone(readScreen(here()).side))) layout = go(layout, here(), own() ? panel && barring(panel, gone) : lookOf(here()))
  // Tabs that could not be read stay on the server until the person goes somewhere here.
  saved = JSON.stringify(fits ? from : layout)
  settle(layout)
}
