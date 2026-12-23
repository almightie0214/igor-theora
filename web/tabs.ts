import { readScreen, type Route } from './route'

/** What the person opened in the panel and the request card over it, or that they closed it. */
export interface Panel { open: boolean; path: string; card?: string }
/** One tab: the addresses of its sides from the left, the one in use, and its panel once the person opened or closed it. */
export interface Tab { sides: string[]; on: number; panel?: Panel }
/** The tabs of a window and the one it shows. */
export interface Layout { tabs: Tab[]; at: number }

export const blank: Layout = {tabs: [{sides: ['/'], on: 0}], at: 0}
export const narrow = () => innerWidth < 760

/** Whether what was kept somewhere is a layout this console can show. */
export function isLayout(value: unknown): value is Layout {
  const {tabs, at} = (value ?? {}) as Partial<Layout>
  const known = (path: unknown) => typeof path === 'string' && !!readScreen(path).side
  const sides = Array.isArray(tabs) ? tabs.flatMap(tab => tab?.sides) : []
  return Array.isArray(tabs) && !!tabs[at!] && new Set(sides).size === sides.length && sides.every(side => known(side) && readScreen(side).side === side)
    && tabs.every(({sides, on, panel}) => Array.isArray(sides) && sides.length < 3 && !!sides[on] && (!panel || typeof panel.open === 'boolean' && known(panel.path)))
}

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

/** Whether something is open in the panel of a tab, or a request card over it. */
export const holdsPanel = ({panel}: Tab) => !!panel && (panel.open || !!panel.card)

/** Shows an address on the left (0) or the right (1) of the tab that is shown. It leaves the tab it was open in, and takes the
 * place of what stood there. Two sides of one tab change places. `other` stands beside one that was alone in the tab. */
export function split(layout: Layout, address: string, i: number, other: string): Layout {
  const {side} = readScreen(address), tab = shownTab(layout), was = tab.sides.indexOf(side), panel = panelOf(address)
  const rest = was < 0 ? tab.sides.at(i ? 0 : -1)! : tab.sides[1 - was] ?? other, sides = i ? [rest, side] : [side, rest]
  const {tabs, at} = shut(layout, one => sides.includes(one) && !tab.sides.includes(one)).layout
  return {tabs: tabs.with(at, follow({...tab, sides, on: i, ...panel && {panel}})), at}
}

/** Puts a tab before the one with a number. */
export function moveTab({tabs, at}: Layout, from: number, to: number): Layout {
  const next = tabs.toSpliced(from, 1).toSpliced(to > from ? to - 1 : to, 0, tabs[from])
  return {tabs: next, at: next.indexOf(tabs[at])}
}

/** A tab that was closed, or lost a side or what its panel showed, as it was, where it was, and whether the window showed it. */
export interface Shut { tab: Tab; at: number; shown: boolean }

/** A panel, closed when what it shows is gone. */
export const panelWithout = (panel: Panel, gone: (address: string) => boolean): Panel => gone(panel.path) ? {...panel, open: false, path: readScreen(panel.path).side} : panel

/** A tab without the addresses that are gone, which its sides and its panel can both have. */
export function without(tab: Tab, gone: (address: string) => boolean): Tab {
  const sides = tab.sides.filter(side => !gone(side))
  const left = sides.length === tab.sides.length ? tab : !sides.length ? {...tab, sides} : follow({...tab, sides, on: Math.max(0, sides.indexOf(tab.sides[tab.on]))})
  const panel = left.panel && panelWithout(left.panel, gone)
  return panel === left.panel ? left : {...left, panel}
}

/** Closes what is gone, and the tabs that have no side left. The tab on the right takes the place of one the window showed, or else the one on the left. */
export function shut(layout: Layout, gone: (address: string) => boolean): {layout: Layout; closed: Shut[]} {
  const left = layout.tabs.map(tab => without(tab, gone))
  const closed = layout.tabs.flatMap((tab, at) => left[at] === tab ? [] : [{tab, at, shown: at === layout.at}])
  if (!closed.length) return {layout, closed}
  const at = left.slice(0, layout.at).filter(tab => tab.sides.length).length, tabs = left.filter(tab => tab.sides.length)
  return {layout: tabs.length ? {tabs, at: Math.min(at, tabs.length - 1)} : blank, closed}
}

/** Puts back what was closed, except what has been opened elsewhere since. It takes the place of what is left of the tab, or of an empty tab that is alone.
 * The window keeps to the tab it shows, unless it showed the closed one or its own gives way. */
export function reopen(layout: Layout, {tab, at, shown}: Shut): Layout {
  const left = layout.tabs.findIndex(({sides}) => sides.every(side => tab.sides.includes(side)) || layout.tabs.length === 1 && sides.length === 1 && sides[0] === '/')
  const rest = left < 0 ? layout.tabs : layout.tabs.toSpliced(left, 1)
  const back = without(tab, side => rest.some(other => other.sides.includes(side)))
  if (!back.sides.length) return shown ? go(layout, tab.sides[tab.on]) : layout
  const place = left < 0 ? Math.min(at, rest.length) : left, tabs = rest.toSpliced(place, 0, back)
  return {tabs, at: shown || left === layout.at ? place : tabs.indexOf(shownTab(layout))}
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
