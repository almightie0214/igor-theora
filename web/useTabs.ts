import { useEffect, useEffectEvent, useRef } from 'react'
import { act, keyOf, useActions } from './actions'
import { pairFits } from './layout'
import { readScreen } from './route'
import type { Choice } from './RowMenu'
import { useTabDrop, type About } from './TabBar'
import { readPage, readRecent, settle } from './page'
import { addTab, go, holdsPanel, inUse, moveTab, pick, placeOf, reopen, shownTab, shut, split, without, type Layout, type Shut } from './tabs'
import { say } from './text'
import { toast } from './Toast'

interface Around {
  layout: Layout; now: boolean; phone: boolean
  /** The other side and what else the person hid for a while, and the way back to all of it. */
  zen: boolean; big: boolean; plain: () => void
  /** The layout, with what opened in the panel by itself kept in it. */
  held: () => Layout
  /** Opens again what was closed in the panel. */
  reopenItem: (one: ShutItem) => Promise<void>
  /** Goes somewhere for the person, or tells that they leave what is no longer there. */
  move: (next: Layout, hash?: string) => void; left: (next: Layout) => void
  /** The address a Task has beside its conversation. */
  beside: (address: string) => string
  uncover: () => void; openNew: (add: true) => void
  exists: (address: string) => boolean; about: (side: string) => About
}

/** Something that was closed in the panel, by its address, and what stood behind it. */
export interface ShutItem { address: string; before?: string }

/** What a person does to the tabs of the window. A phone has none. */
export function useTabs({layout, now, phone, zen, big, plain, held, reopenItem, move, left, beside, uncover, openNew, exists, about}: Around) {
  // The last ten that were closed, to be opened again as long as this page lives.
  const closed = useRef<(Shut | ShutItem)[]>([])
  const remember = (...these: (Shut | ShutItem)[]) => { closed.current = [...closed.current, ...these].slice(-10) }
  function close(gone: (side: string) => boolean) {
    // What is open in the panel stays with its tab.
    const {layout, closed: these} = shut(readPage().layout!, address => readScreen(address).side === address && gone(address))
    // The first of them comes back first: each remembers its place among the ones before it.
    remember(...these.filter(({tab}) => tab.sides.some(side => side !== '/')).reverse())
    left(layout)
    settle(layout)
  }
  const closeTab = (at: number) => close(side => layout.tabs[at].sides.includes(side))
  function back() {
    while (closed.current.length) {
      const one = closed.current.pop()!
      if ('address' in one) {
        if (!exists(one.address)) continue
        return void reopenItem(one)
      }
      const tab = without(one.tab, address => !exists(address))
      if (tab.sides.length) return move(reopen(readPage().layout!, {...one, tab, shown: true}))
    }
    toast(say('다시 열 탭이 없습니다'))
  }
  function open(address: string, at?: number) {
    const to = beside(address)
    move(addTab(readPage().layout!, to, at), readScreen(to).hash)
  }
  /** Opens an address, or else what was used last, beside what the tab shows or instead of the side it already has there. */
  function openBeside(address?: string, i = 1) {
    const layout = held(), tab = shownTab(layout), other = lastUsed(layout), to = address ? beside(address) : other
    if (!other && (!to || !tab.sides[1] && readScreen(to).side === inUse(layout))) return toast(say('나란히 볼 다른 대화가 없습니다'))
    const next = split(layout, to, i, other)
    move(next, readScreen(to).hash)
    paired(next)
  }
  /** Opens two addresses beside each other, the first in the place of what the tab shows. */
  function openPair(one: string, two: string) {
    const next = split(go(held(), one), two, 1, one)
    move(next)
    paired(next)
  }
  function paired(next: Layout) {
    plain()
    if (!pairFits(innerWidth, holdsPanel(shownTab(next)))) toast(say('창이 좁아 한쪽만 보입니다. 넓히면 함께 보입니다'))
    requestAnimationFrame(() => act('box'))
  }
  /** What to show beside the side in use: the last one used before it, best one that no tab holds, or a new conversation. */
  function lastUsed(layout: Layout) {
    const here = inUse(layout), used = [...readRecent(), ...layout.tabs.flatMap(tab => tab.sides)].filter(side => side !== here && side !== '/' && side !== '/archive' && exists(side))
    return used.find(side => !placeOf(layout, side)) ?? used[0] ?? (here === '/' ? '' : '/')
  }
  const tab = shownTab(layout), closeSide = (i: number) => close(side => side === tab.sides[i])
  const indexOf = (id: string) => layout.tabs.findIndex(({sides}) => about(sides[0]).id === id)
  const drop = useTabDrop(layout.tabs.length, (id, to) => { if (indexOf(id) >= 0) settle(moveTab(layout, indexOf(id), to)) }, open)
  /** What is let go over the sides: a row, or a tab with the address it has by then. */
  function dropBeside(address: string, i: 0 | 1) {
    const from = drop.held && layout.tabs[indexOf(drop.held)]
    // The tab gives its side away and is gone before it could tell that the drag has ended.
    drop.hold(undefined)
    if (from) openBeside(from.sides[from.on], i)
    else if (!drop.held) openBeside(address, i)
  }
  // The middle button opens a row of the lists and of the find window in a tab of its own.
  const opened = useEffectEvent((e: MouseEvent) => {
    const place = e.button === 1 && !phone && (e.target as Element).closest<HTMLElement>('[data-place]')?.dataset.place
    if (!place) return
    // The browser would start to scroll with the pointer.
    e.preventDefault()
    if (e.type === 'auxclick') open(place)
  })
  useEffect(() => {
    document.addEventListener('mousedown', opened)
    document.addEventListener('auxclick', opened)
    return () => {
      document.removeEventListener('mousedown', opened)
      document.removeEventListener('auxclick', opened)
    }
  }, [])
  useActions(phone ? {} : {newTab: () => openNew(true), reopenTab: back,
    split: () => { if (!tab.sides[1]) openBeside(); else if (zen || big) plain(); else { closeSide(1 - tab.on); if (now) uncover() } },
    otherSide: !!tab.sides[1] && (() => {
      if (zen) plain()
      move(pick(layout, layout.at, 1 - tab.on))
      requestAnimationFrame(() => act('box'))
    })})
  return {
    remember, close: () => closeTab(layout.at),
    open: phone ? undefined : (address: string) => open(address), beside: phone ? undefined : openBeside, pair: phone ? undefined : openPair, dropBeside: phone ? undefined : dropBeside, closeSide,
    /** What the menu of a tab does with it, as long as it is there. */
    choices(id: string): Choice[] | undefined {
      const at = layout.tabs.findIndex(tab => tab.sides.some(side => about(side).id === id)), sides = layout.tabs[at]?.sides
      return sides && [{name: say('탭 닫기'), icon: 'close', side: keyOf('closeTab'), run: () => closeTab(at)},
        ...layout.tabs.length > 1 ? [{name: say('다른 탭 닫기'), run: () => close(side => !sides.includes(side))}] : []]
    },
    bar: {layout, covered: now, about, drop, close: closeTab, add: () => openNew(true),
      pick(tab: number, side: number) { if (!now && tab === layout.at && side === layout.tabs[tab].on) act('box'); else move(pick(layout, tab, side)) }},
  }
}
