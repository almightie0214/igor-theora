import { useSyncExternalStore } from 'react'
import { readOver, readScreen, type Route } from './route'

/** What the person opened in the panel and the request card over it, or that they closed it. */
export interface Panel { open: boolean; path: string; card?: string }
/** One tab: the addresses of its sides from the left, the one in use, and its panel once the person opened or closed it. */
export interface Tab { sides: string[]; on: number; panel?: Panel }
/** The tabs of a window and the one it shows. */
export interface Layout { tabs: Tab[]; at: number }

export const blank: Layout = {tabs: [{sides: ['/'], on: 0}], at: 0}
const narrow = () => innerWidth < 760

/** Finds the tab and the side that have an address. An address is open in one place at most. */
export function placeOf({tabs}: Layout, side: string): [number, number] | undefined {
  for (const [at, tab] of tabs.entries()) if (tab.sides.includes(side)) return [at, tab.sides.indexOf(side)]
}
export const shownTab = ({tabs, at}: Layout) => tabs[at]
export const inUse = (layout: Layout) => { const {sides, on} = shownTab(layout); return sides[on] }

/** The address of the page: that of the side in use, with what its panel shows. */
export function addressOf(layout: Layout) {
  const {panel} = shownTab(layout), side = inUse(layout)
  return panel?.open && readScreen(panel.path).side === side ? panel.path : side
}

export function routeOf({sides, panel}: Tab, i: number, hash = ''): Route {
  const own = panel && readScreen(panel.path).side === sides[i] ? panel : undefined
  return {...readScreen((own?.path ?? sides[i]) + hash), panel: own ? own.open : panel || sides.length > 1 ? false : undefined, card: own?.card}
}

/** What an address opens in the panel, if it names something for it. */
export function panelOf(address: string, {panel, card}: {panel?: boolean; card?: string} = {}): Panel | undefined {
  const {id, view, path} = readScreen(address), named = !!(id || view)
  return named || panel !== undefined || card ? {open: panel ?? named, path, ...card && {card}} : undefined
}

/** A view of the whole conversation, not of one thing in it. */
const whole = (path: string) => ['agents', 'changes', 'todos', 'canvas', 'terminal'].includes(readScreen(path).view)

/** Fits the panel of a tab to the side in use after that or its content changed. */
function follow(tab: Tab): Tab {
  const {panel, sides, on} = tab, to = sides[on]
  if (!panel) return tab
  const {side, view} = readScreen(panel.path)
  if (side === to) return tab
  // On a phone the panel covers the conversation the person asked for.
  if (narrow()) return {...tab, panel: undefined}
  if (sides.includes(side) && (panel.card || panel.open && !whole(panel.path))) return tab
  if (!panel.open) return {...tab, panel: {open: false, path: to}}
  const next = !whole(panel.path) ? '' : to.startsWith('/c/') ? to + '/panel/' + view : to.startsWith('/task/') ? to : ''
  return {...tab, panel: next ? {open: true, path: next} : undefined}
}

/** Goes to an address: to where it is open, or else it takes the place of what `from` or the side in use shows. A panel
 * that is given becomes the one of the tab, and null leaves it as if it had never been opened or closed. */
export function go(layout: Layout, address: string, panel?: Panel | null, from = inUse(layout)): Layout {
  const {side} = readScreen(address)
  if (!side) return layout
  const [at, i] = placeOf(layout, side) ?? placeOf(layout, from) ?? [layout.at, shownTab(layout).on]
  const was = layout.tabs[at]
  // The panel of a side can show something else while the person uses the other side.
  const on = side === from && at === layout.at && panel && !whole(panel.path) ? was.on : i
  const tab: Tab = {...was, sides: was.sides.with(i, side), on, ...panel !== undefined && {panel: panel ?? undefined}}
  return {tabs: layout.tabs.with(at, follow(tab)), at}
}

/** Opens an address in a tab of its own on the right of the one shown or in the place given, unless it is open already. */
export function addTab(layout: Layout, address: string, at = layout.at + 1): Layout {
  const {side} = readScreen(address)
  return !side || placeOf(layout, side) ? go(layout, address, panelOf(address)) : {tabs: layout.tabs.toSpliced(at, 0, {sides: [side], on: 0, panel: panelOf(address)}), at}
}

/** Uses a side that is open. */
export const pick = ({tabs}: Layout, at: number, on: number): Layout => ({tabs: tabs.with(at, follow({...tabs[at], on})), at})

/** Puts a tab before the one with a number. */
export function moveTab({tabs, at}: Layout, from: number, to: number): Layout {
  const next = tabs.toSpliced(from, 1).toSpliced(to > from ? to - 1 : to, 0, tabs[from])
  return {tabs: next, at: next.indexOf(tabs[at])}
}

/** A tab that was closed or lost a side, as it was, where it was, and whether the window showed it. */
export interface Shut { tab: Tab; at: number; shown: boolean }

/** A tab with some of its sides. */
export function only(tab: Tab, stays: (side: string) => boolean): Tab {
  const sides = tab.sides.filter(stays)
  return sides.length === tab.sides.length || !sides.length ? {...tab, sides} : follow({...tab, sides, on: Math.max(0, sides.indexOf(tab.sides[tab.on]))})
}

/** Closes sides, and the tabs that have none left. The tab on the right takes the place of one the window showed, or else the one on the left. */
export function shut(layout: Layout, gone: (side: string) => boolean): {layout: Layout; closed: Shut[]} {
  const closed = layout.tabs.flatMap((tab, at) => tab.sides.some(gone) ? [{tab, at, shown: at === layout.at}] : [])
  if (!closed.length) return {layout, closed}
  const left = layout.tabs.map(tab => only(tab, side => !gone(side)))
  const at = left.slice(0, layout.at).filter(tab => tab.sides.length).length, tabs = left.filter(tab => tab.sides.length)
  return {layout: tabs.length ? {tabs, at: Math.min(at, tabs.length - 1)} : blank, closed}
}

/** Puts back what was closed, except what has been opened elsewhere since. */
export function reopen(layout: Layout, {tab, at}: Shut): Layout {
  const alone = layout.tabs.findIndex(({sides}) => sides.length === 1 && (tab.sides.includes(sides[0]) || layout.tabs.length === 1 && sides[0] === '/'))
  const rest = alone < 0 ? layout.tabs : layout.tabs.toSpliced(alone, 1)
  const back = only(tab, side => !rest.some(other => other.sides.includes(side)))
  if (!back.sides.length) return go(layout, tab.sides[tab.on])
  const place = alone < 0 ? Math.min(at, rest.length) : alone
  return {tabs: rest.toSpliced(place, 0, back), at: place}
}

/** An address became another by itself. The side that has it follows, also out of sight, and takes the place of one that had the new address already. */
export function rename(layout: Layout, from: string, to: string): Layout {
  if (from === to || !placeOf(layout, from)) return layout
  const twice = inUse(layout) === to, left = shut(layout, side => side === to).layout
  const [at, i] = placeOf(left, from)!, tab = left.tabs[at]
  const {panel} = tab, own = panel && readScreen(panel.path).side === from
  // A Task keeps its own address behind that of its conversation.
  const path = own && (from.startsWith('/task/') ? to + panel.path : to + panel.path.slice(from.length))
  return {tabs: left.tabs.with(at, {...tab, sides: tab.sides.with(i, to), ...path && {panel: {...panel, path}}}), at: twice ? at : left.at}
}

// The window: its layout once that is known, what lies over it, and the place in the conversation the address names.
interface Page { layout?: Layout; now: boolean; settings?: ReturnType<typeof readOver>['settings']; hash: string }
const key = 'theora.layout'
const kept = sessionStorage.getItem(key)
const here = () => location.pathname + location.search
const covered = () => { const {now, settings} = readOver(); return now || !!settings }
/** Whether the page wrote the entry of the visited pages that is open, and not the person or the app. */
const own = () => !!history.state && 'panel' in history.state
let page: Page = {...readOver(), hash: location.hash, layout: kept ? undefined : covered() ? blank : go(blank, here(), panelOf(here()))}
const listeners = new Set<() => void>()
const subscribe = (listener: () => void) => { listeners.add(listener); return () => { listeners.delete(listener) } }
export const readPage = () => page
export const usePage = () => useSyncExternalStore(subscribe, readPage)
/** Reads the address again after it changed. */
export function look(layout = page.layout) {
  page = {...readOver(), hash: location.hash, layout}
  listeners.forEach(listener => listener())
}

function show(layout: Layout, hash: string, replace: boolean) {
  const url = addressOf(layout) + hash, state = {panel: shownTab(layout).panel ?? null}
  if (here() + location.hash !== url || JSON.stringify(history.state) !== JSON.stringify(state)) history[replace ? 'replaceState' : 'pushState'](state, '', url)
  put(layout)
}
function put(layout: Layout) {
  sessionStorage.setItem(key, JSON.stringify(layout))
  look(layout)
}
/** The person moved. */
export const visit = (layout: Layout, hash = '', replace = false) => show(layout, hash, replace)
/** Something changed without the person having gone anywhere. */
export function settle(layout: Layout) {
  if (covered()) put(layout)
  else show(layout, page.layout && inUse(page.layout) === inUse(layout) ? location.hash : '', true)
}
export function renamed(from: string, to: string) { if (page.layout) settle(rename(page.layout, from, to)) }
/** Opens the overview or the settings over the tabs. */
export function cover(path: string) {
  if (location.pathname !== path) history.pushState({panel: null}, '', path)
  look()
}

// The window finds these tabs again after a reload, and the address is one it can go back to.
if (page.layout) settle(page.layout)

/** Shows what the window showed before it was read again, without what is gone, and then the address the person asked for. */
export function begin(exists: (side: string) => boolean) {
  let layout = shut(JSON.parse(kept!), side => !exists(side)).layout
  if (!covered() && here() !== '/' && (!own() || exists(readScreen(here()).side))) layout = go(layout, here(), own() ? history.state.panel : panelOf(here()))
  settle(layout)
}
