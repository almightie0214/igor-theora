import { useEffect, useEffectEvent, useRef } from 'react'
import { act, keyOf, useActions } from './actions'
import { readScreen } from './route'
import type { Choice } from './RowMenu'
import { useTabDrop, type About } from './TabBar'
import { readPage, settle } from './page'
import { addTab, moveTab, only, pick, reopen, shut, type Layout, type Shut } from './tabs'
import { say } from './text'
import { toast } from './Toast'

interface Around {
  layout: Layout; now: boolean; phone: boolean
  /** Goes somewhere for the person, or tells that they leave what is no longer there. */
  move: (next: Layout, hash?: string) => void; left: (next: Layout) => void
  /** The address a Task has beside its conversation. */
  beside: (address: string) => string
  uncover: () => void; openNew: (add: true) => void
  exists: (side: string) => boolean; about: (side: string) => About
}

/** What a person does to the tabs of the window. A phone has none. */
export function useTabs({layout, now, phone, move, left, beside, uncover, openNew, exists, about}: Around) {
  // The last ten that were closed, to be opened again as long as this page lives.
  const closed = useRef<Shut[]>([])
  function close(gone: (side: string) => boolean) {
    const {layout, closed: these} = shut(readPage().layout!, gone)
    // The first of them comes back first: each remembers its place among the ones before it.
    closed.current = [...closed.current, ...these.filter(({tab}) => tab.sides.some(side => side !== '/')).reverse()].slice(-10)
    left(layout)
    settle(layout)
  }
  const closeTab = (at: number) => close(side => layout.tabs[at].sides.includes(side))
  function back() {
    while (closed.current.length) {
      const one = closed.current.pop()!, tab = only(one.tab, exists)
      if (tab.sides.length) return move(reopen(readPage().layout!, {...one, tab}))
    }
    toast(say('다시 열 탭이 없습니다'))
  }
  function open(address: string, at?: number) {
    const to = beside(address)
    move(addTab(readPage().layout!, to, at), readScreen(to).hash)
  }
  const drop = useTabDrop(layout.tabs.length, (from, to) => settle(moveTab(layout, from, to)), open)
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
  useActions(phone ? {} : {newTab: () => openNew(true), closeTab: now ? uncover : () => closeTab(layout.at), reopenTab: back})
  return {
    open: phone ? undefined : (address: string) => open(address),
    choices(id: string): Choice[] {
      const at = layout.tabs.findIndex(tab => tab.sides.some(side => about(side).id === id)), {sides} = layout.tabs[at]
      return [{name: say('탭 닫기'), icon: 'close', side: keyOf('closeTab'), run: () => closeTab(at)},
        ...layout.tabs.length > 1 ? [{name: say('다른 탭 닫기'), run: () => close(side => !sides.includes(side))}] : []]
    },
    bar: {layout, covered: now, about, drop, close: closeTab, add: () => openNew(true),
      pick(tab: number, side: number) { if (!now && tab === layout.at && side === layout.tabs[tab].on) act('box'); else move(pick(layout, tab, side)) }},
  }
}
