import { addressFor, isShared, itemOf, keyOf, onlyBeside, readScreen, type Screen } from './route'

/** What the window goes back to: whether the panel is open, what stands in front, empty for the page that lists what can be opened, and
 * the request card over it, as the address of its conversation with the card behind a #. Without `open` nobody opened or closed it. */
export interface Look { open?: boolean; at: string; card?: string }
/** The panel of a tab, with all that is open in it from the left. What belongs to a conversation beside which it is not shown stays, out of sight.
 * `under` is the one of them that stands under what is in front. */
export interface Panel extends Look { items: string[]; under?: string }
/** One tab: the addresses of its sides from the left, the one in use, and its panel. */
export interface Tab { sides: string[]; on: number; panel?: Panel }
/** The tabs of a window and the one it shows. */
export interface Layout { tabs: Tab[]; at: number }

export const blank: Layout = {tabs: [{sides: ['/'], on: 0}], at: 0}
export const narrow = () => innerWidth < 760
/** Whether the panel is high enough for two parts, also while the message box stands below it. */
export const tall = () => !narrow() && innerHeight >= 520

/** Whether what was kept somewhere is a layout this console can show. */
export function isLayout(value: unknown): value is Layout {
  const {tabs, at} = (value ?? {}) as Partial<Layout>
  const known = (path: unknown) => typeof path === 'string' && readScreen(path).side === path
  const sides = Array.isArray(tabs) ? tabs.flatMap(tab => tab?.sides) : []
  return Array.isArray(tabs) && !!tabs[at!] && new Set(sides).size === sides.length && sides.every(known)
    && tabs.every(({sides, on, panel}) => Array.isArray(sides) && sides.length < 3 && !!sides[on] && (!panel || isPanel(panel)))
}
const isPanel = ({open, items, at, under}: Partial<Panel>) => [undefined, true, false].includes(open) && Array.isArray(items)
  && items.every(item => typeof item === 'string' && (isShared(item) || itemOf(item) === item)) && (at === '' || items.includes(at!)) && (under === undefined || items.includes(under))

/** Finds the tab and the side that have an address. An address is open in one place at most. */
export function placeOf({tabs}: Layout, side: string): [number, number] | undefined {
  for (const [at, tab] of tabs.entries()) if (tab.sides.includes(side)) return [at, tab.sides.indexOf(side)]
}
export const shownTab = ({tabs, at}: Layout) => tabs[at]
export const inUse = (layout: Layout) => { const {sides, on} = shownTab(layout); return sides[on] }

/** Whether something in the panel can be seen beside the sides of a tab. */
const seen = ({sides, on}: Tab, item: string) => isShared(item) ? sides[on].startsWith('/c/') && ['', sides[on]].includes(onlyBeside(item)) : !!item && sides.includes(readScreen(item).side)
export const itemsOf = (tab: Tab) => tab.panel?.items.filter(item => seen(tab, item)) ?? []
/** What stands under the one in front. In a low window, and while it is in front itself, it is one of the row. */
export const underOf = (tab: Tab) => { const {open, at, under = ''} = tab.panel ?? {}; return open && under !== at && seen(tab, under) && tall() ? under : '' }
/** What a side shows in the panel, if it is of that side. */
export function partOf({sides, on}: Tab, item: string, i: number): Screen | undefined {
  if (item && (isShared(item) ? i === on : readScreen(item).side === sides[i])) return readScreen(addressFor(item, sides[i]))
}
/** What a side has in front in the panel. */
export const frontOf = (tab: Tab, i: number) => tab.panel?.open ? partOf(tab, tab.panel.at, i) : undefined
/** The address of the page: that of the side in use, with what it has in front in the panel. */
export const addressOf = (layout: Layout) => frontOf(shownTab(layout), shownTab(layout).on)?.path ?? inUse(layout)

/** What an address opens in the panel, if it names something for it. */
export function lookOf(address: string): Look | undefined {
  const at = itemOf(address)
  return at ? {open: true, at} : undefined
}

/** What takes the place of something in front: what stands on its right, or else on its left, and with nothing else what stands under it. */
function nextTo(tab: Tab, gone: (item: string) => boolean = () => false) {
  const {items, at, under} = tab.panel!, i = items.indexOf(at), can = (item: string) => item !== under && seen(tab, item) && !gone(item)
  return items.slice(i + 1).find(can) ?? items.slice(0, Math.max(0, i)).findLast(can) ?? (under && seen(tab, under) && !gone(under) ? under : '')
}

/** Fits the panel of a tab to its sides after they or the one in use changed. */
function follow(was: Tab, tab: Tab): Tab {
  const {panel, sides, on} = tab
  if (!panel || was.on === on && was.sides.join() === sides.join()) return tab
  // On a phone the panel covers the conversation the person asked for.
  if (narrow()) return {...tab, panel: {...panel, open: undefined, card: undefined}}
  const {open, at} = panel, card = panel.card && sides.includes(panel.card.split('#')[0]) ? panel.card : undefined
  if (open === false || open && !at && sides[on].startsWith('/c/')) return {...tab, panel: {...panel, card}}
  const front = seen(tab, at) ? at : nextTo(tab)
  return {...tab, panel: {...panel, card, open: !!front || undefined, at: front || at}}
}

const most = 30
/** Shows something in the panel of a tab: what is open there already comes to the front, and anything else stands on the right of what was
 * there. What is left out stays as it is, but the card. Null shows it as it was before anyone opened it. */
export function show(tab: Tab, how: Partial<Look> | null): Tab {
  const {open, items, at, under}: Panel = tab.panel ?? {items: [], at: ''}
  if (!how) return tab.panel ? {...tab, panel: {items, at, under, open: itemsOf(tab).length ? false : undefined}} : tab
  const front = how.at ?? (!how.open || !items.length || seen(tab, at) ? at : nextTo(tab))
  const same = items.findIndex(item => keyOf(item) === keyOf(front)), here = items.indexOf(at)
  const next = !front ? items : same < 0 ? items.toSpliced(here < 0 ? items.length : here + 1, 0, front) : items.with(same, front)
  // A shell would go on with nothing left to find it by.
  const spare = next.length > most ? next.filter(item => item !== front && !readScreen(item).shell) : [], gone = spare.find(item => !seen(tab, item)) ?? spare[0]
  // What is open under the one in front stays there.
  const low = !!under && keyOf(under) === keyOf(front)
  return {...tab, panel: {open: how.open ?? open, items: gone ? next.filter(item => item !== gone) : next, at: low && underOf(tab) ? at : front, under: low ? front : under === gone ? undefined : under, card: how.card}}
}

/** Shows something in the panel of the tab in sight. */
export const change = (layout: Layout, how: Partial<Look> | null): Layout => ({...layout, tabs: layout.tabs.with(layout.at, show(shownTab(layout), how))})

/** Puts something in the panel on the right of another, in front or behind what is there. */
export function addItem(layout: Layout, item: string, by: string, front: boolean): Layout {
  const {panel} = shownTab(layout)
  if (front || !panel) return change(layout, {open: true, at: item})
  return {...layout, tabs: layout.tabs.with(layout.at, {...shownTab(layout), panel: {...panel, items: panel.items.toSpliced(panel.items.indexOf(by) + 1, 0, item)}})}
}

/** Goes to an address: to where it is open, or else it takes the place of what `from` or the side in use shows. */
export function go(layout: Layout, address: string, how?: Partial<Look> | null, from = inUse(layout)): Layout {
  const {side} = readScreen(address)
  if (!side) return layout
  const [at, i] = placeOf(layout, side) ?? placeOf(layout, from) ?? [layout.at, shownTab(layout).on]
  const was = layout.tabs[at]
  // The panel of a side can show something else while the person uses the other side.
  const on = side === from && at === layout.at && how && !isShared(how.at ?? '') ? was.on : i
  const tab = follow(was, {...was, sides: was.sides.with(i, side), on})
  return {tabs: layout.tabs.with(at, how === undefined ? tab : show(tab, how)), at}
}

/** Opens an address in a tab of its own on the right of the one shown or in the place given, unless it is open already. */
export function addTab(layout: Layout, address: string, at = layout.at + 1): Layout {
  const {side} = readScreen(address), look = lookOf(address), tab = {sides: [side], on: 0}
  return !side || placeOf(layout, side) ? go(layout, address, look) : {tabs: layout.tabs.toSpliced(at, 0, look ? show(tab, look) : tab), at}
}

/** Uses a side that is open. */
export const pick = ({tabs}: Layout, at: number, on: number): Layout => ({tabs: tabs.with(at, follow(tabs[at], {...tabs[at], on})), at})

/** Whether something is open in the panel of a tab, or a request card over it. */
export const holdsPanel = ({panel}: Tab) => !!panel && (!!panel.open || !!panel.card)

/** Shows an address on the left (0) or the right (1) of the tab that is shown. It leaves the tab it was open in, and takes the
 * place of what stood there. Two sides of one tab change places. `other` stands beside one that was alone in the tab. */
export function split(layout: Layout, address: string, i: number, other: string): Layout {
  const {side} = readScreen(address), tab = shownTab(layout), was = tab.sides.indexOf(side), look = lookOf(address)
  const rest = was < 0 ? tab.sides.at(i ? 0 : -1)! : tab.sides[1 - was] ?? other, sides = i ? [rest, side] : [side, rest]
  const {tabs, at} = shut(layout, one => sides.includes(one) && !tab.sides.includes(one)).layout
  const next = follow(tab, {...tab, sides, on: i})
  return {tabs: tabs.with(at, look ? show(next, look) : next), at}
}

/** Puts what stands in one place of a list before what stands in another. */
const put = <T,>(list: T[], from: number, to: number) => list.toSpliced(from, 1).toSpliced(to > from ? to - 1 : to, 0, list[from])
/** Puts a tab before the one with a number. */
export function moveTab({tabs, at}: Layout, from: number, to: number): Layout {
  const next = put(tabs, from, to)
  return {tabs: next, at: next.indexOf(tabs[at])}
}
/** Puts something in the panel before another, or behind the last. */
export function moveItem({tabs, at}: Layout, item: string, to?: string): Layout {
  const {panel} = tabs[at]
  return !panel ? {tabs, at} : {tabs: tabs.with(at, {...tabs[at], panel: {...panel, items: put(panel.items, panel.items.indexOf(item), to === undefined ? panel.items.length : panel.items.indexOf(to))}}), at}
}

/** Puts something else in the place of what is open in a panel. */
export function swapItem({tabs, at}: Layout, item: string, to: string): Layout {
  const now = (one: string) => one === item ? to : one
  return {tabs: tabs.map(tab => tab.panel?.items.includes(item) ? {...tab, panel: {...tab.panel, items: tab.panel.items.map(now), at: now(tab.panel.at), under: tab.panel.under && now(tab.panel.under)}} : tab), at}
}

/** Puts something in the panel under what is in front, or back in front. What stood there goes back to the row. */
export function lower({tabs, at}: Layout, item: string, down: boolean): Layout {
  const tab = tabs[at], panel = tab.panel!, front = !down ? item : panel.at === item ? nextTo({...tab, panel: {...panel, under: item}}, one => one === item) || (panel.under ?? '') : panel.at
  return {tabs: tabs.with(at, {...tab, panel: {...panel, open: true, at: front, under: down ? item : undefined}}), at}
}

/** A tab that was closed, or lost a side or something in its panel, as it was, where it was, and whether the window showed it. */
export interface Shut { tab: Tab; at: number; shown: boolean }

/** A tab without what is gone from its panel, which closes with the last thing in it. */
export function drop(tab: Tab, gone: (item: string) => boolean): Tab {
  const {panel} = tab
  if (!panel?.items.some(gone)) return tab
  const items = panel.items.filter(item => !gone(item)), under = panel.under && !gone(panel.under) ? panel.under : undefined
  if (!panel.at || items.includes(panel.at)) return {...tab, panel: {...panel, items, under}}
  const at = nextTo(tab, gone)
  return {...tab, panel: {...panel, items, at, under, open: panel.open && !!at}}
}

/** Takes what is gone out of the panels of all tabs. */
export const sweep = ({tabs, at}: Layout, gone: (item: string) => boolean): Layout => ({tabs: tabs.map(tab => drop(tab, gone)), at})

/** A tab without the addresses that are gone, which its sides and its panel can both have. */
export function without(tab: Tab, gone: (address: string) => boolean): Tab {
  const left = drop(tab, gone), sides = tab.sides.filter(side => !gone(side))
  return sides.length === tab.sides.length ? left : !sides.length ? {...left, sides} : follow(tab, {...left, sides, on: Math.max(0, sides.indexOf(tab.sides[tab.on]))})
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
  const [at, i] = placeOf(left, from)!, tab = left.tabs[at], {panel} = tab
  // A Task keeps its own address behind that of its conversation.
  const moves = (item: string) => item.startsWith('/task/') && readScreen(item).side === from, moved = (item: string) => moves(item) ? to + item : item
  const items = panel?.items.filter(item => !panel.items.some(other => moves(other) && keyOf(moved(other)) === keyOf(item))).map(moved)
  return {tabs: left.tabs.with(at, {...tab, sides: tab.sides.with(i, to), ...panel && {panel: {...panel, items: items!, at: moved(panel.at), under: panel.under && moved(panel.under)}}}), at: twice ? at : left.at}
}
