import { Fragment, useContext, useEffect, useLayoutEffect, useRef, useState, type DragEvent, type RefObject } from 'react'
import { tip } from './actions'
import { pageDragType, placeType } from './Attachments'
import { Dot, type Attention } from './attention'
import { inApp } from './Desktop'
import { Icon, IconButton } from './icons'
import { LabelMark } from './RowMenu'
import { Rename, Rows } from './rows'
import type { Layout } from './tabs'
import { say } from './text'
import { hideTip } from './Tips'
import './tabs.css'

/** What an address shows, for its name where the screen itself is not read. The id is the conversation's or the Task's, and that of a
 * new conversation stays the same when its address changes. */
export interface About { id: string; name: string; label?: number; at?: Attention; /** Its model, where others that got the same words have the same name. */ model?: string }

/** The mark of the label, the state while there is something to say, and the name. */
export const Named = ({of: {name, label, at, model}, open}: {of: About; /** Its screen shows it all, also when others look on. */ open?: boolean}) => <>{label && <LabelMark id={label}/>}{at && <Dot at={at}/>}<span className={open ? 'ell' : 'ell priv'}>{name}</span>{model && <span className="by">{model}</span>}</>

/** Tabs dragged to another place among the tabs, and rows of the lists dragged there to be opened. A tab is held by what its first
 * side shows: the tabs can change while the person drags. */
export function useTabDrop(count: number, move: (held: string, to: number) => void, open: (address: string, at: number) => void) {
  const [held, setHeld] = useState<string>()
  // The number of the tab that what is dragged would stand before, which can be one past the last.
  const [spot, setSpot] = useState<{at: number; tab: boolean}>()
  return {held, spot: spot?.tab ? spot.at : undefined, hold: setHeld, handlers: {
    'data-over': spot && !spot.tab || undefined,
    onDragOver(e: DragEvent) {
      if (!Array.from(e.dataTransfer.types).includes(placeType)) return
      e.preventDefault()
      e.dataTransfer.dropEffect = 'move'
      const tab = (e.target as Element).closest<HTMLElement>('.tab'), {left = 0, width = 0} = tab?.getBoundingClientRect() ?? {}
      const at = tab ? [...tab.parentElement!.children].indexOf(tab) + Number(e.clientX > left + width / 2) : count
      if (spot?.at !== at || spot.tab !== !!tab) setSpot({at, tab: !!tab})
    },
    onDragLeave(e: DragEvent<HTMLElement>) { if (!e.currentTarget.contains(e.relatedTarget as Node)) setSpot(undefined) },
    onDrop(e: DragEvent) {
      if (!spot) return
      e.preventDefault()
      setSpot(undefined)
      setHeld(undefined)
      if (held === undefined) open(e.dataTransfer.getData(placeType), spot.at)
      else move(held, spot.at)
    },
  }}
}

/** Animates newly added tabs and FLIP-glides sibling tabs when the tab order or count changes. */
function useTabMotion(box: RefObject<HTMLDivElement | null>, order: string) {
  const prev = useRef<Map<string, DOMRect>>(undefined)
  useLayoutEffect(() => {
    const list = box.current
    if (!list) return
    const items = [...list.querySelectorAll<HTMLElement>(':scope > .tab[data-tab-id]')]
    const next = new Map(items.map(el => [el.dataset.tabId!, el.getBoundingClientRect()]))
    if (prev.current && !matchMedia('(prefers-reduced-motion: reduce)').matches) {
      const opts = {duration: 180, easing: 'cubic-bezier(.22, 1, .36, 1)'}
      for (const el of items) {
        if (typeof el.animate !== 'function') continue
        const id = el.dataset.tabId!, was = prev.current.get(id), curr = next.get(id)!
        if (!was) el.animate([{opacity: 0, transform: 'translateX(-10px) scale(.94)'}, {opacity: 1, transform: 'none'}], opts)
        else if (Math.abs(was.left - curr.left) > 1) el.animate([{transform: `translateX(${was.left - curr.left}px)`}, {transform: 'none'}], opts)
      }
    }
    prev.current = next
  }, [box, order])
}

/** The open tabs, in the place of the name of the one conversation. */
export function TabBar({layout: {tabs, at}, covered, pair, about, drop: {held, hold, spot}, pick, close, add}: {
  layout: Layout; /** The overview lies over what they show. */ covered: boolean
  /** The two sides of the tab that is shown tell their names themselves. */
  pair: boolean; about: (side: string) => About; drop: ReturnType<typeof useTabDrop>
  pick: (tab: number, side: number) => void; close: (tab: number) => void; add: () => void
}) {
  const box = useRef<HTMLDivElement>(null)
  const {open, renaming, menu} = useContext(Rows)
  useTabMotion(box, tabs.map(({sides}) => about(sides[0]).id).join('\0'))
  // The first size it tells is the one it has now.
  useLayoutEffect(() => {
    const resize = new ResizeObserver(() => { box.current!.querySelector('.tab.on')?.scrollIntoView({block: 'nearest', inline: 'nearest'}) })
    resize.observe(box.current!)
    return () => resize.disconnect()
  }, [at, tabs.length, covered])
  useEffect(() => {
    if (!inApp()) return
    function press(e: KeyboardEvent) {
      const n = e.ctrlKey && !e.altKey && !e.shiftKey ? Number(/^Digit([1-9])$/.exec(e.code)?.[1]) : 0
      if (!n || document.querySelector('dialog[open]') || (e.target as Element).closest?.('.term')) return
      e.preventDefault()
      e.stopPropagation()
      const to = n === 9 ? tabs.length - 1 : n - 1
      if (tabs[to]) pick(to, tabs[to].on)
    }
    window.addEventListener('keydown', press, true)
    return () => window.removeEventListener('keydown', press, true)
  })
  return <>
    <div className="tabs" role="tablist" aria-label={say('열어 둔 대화')} ref={box} onWheel={e => { box.current!.scrollLeft += e.deltaY || e.deltaX }}>
      {tabs.map(({sides, on}, i) => {
        const here = i === at && !covered, name = about(sides[0]).id
        return <div key={name} data-tab-id={name} role="presentation" draggable={!renaming}
          className={['tab', here && 'on', sides.length > 1 && 'duo', held === name && 'drag', spot === i ? 'before' : spot === tabs.length && i === spot - 1 && 'after'].filter(Boolean).join(' ')}
          onMouseDown={e => { if (e.button === 1) e.preventDefault() }} onAuxClick={e => { if (e.button === 1) close(i) }}
          onDragStart={e => {
            hideTip()
            e.dataTransfer.effectAllowed = 'move'
            e.dataTransfer.setData(pageDragType, '')
            e.dataTransfer.setData(placeType, sides[on])
            e.dataTransfer.setData('text/plain', about(sides[on]).name)
            // Changing the tab while the browser takes its picture would end the drag.
            setTimeout(() => hold(name))
          }} onDragEnd={() => hold(undefined)}>
          {sides.map((side, j) => {
            const of = about(side)
            return <Fragment key={of.id}>{j > 0 && <i className="cut"/>}
              {renaming?.place === 'title' && renaming.id === of.id && !(pair && i === at) ? <Rename id={of.id} title={of.name} place="title"/>
                : <button type="button" role="tab" className={here && j === on ? 'tname in' : 'tname'} aria-selected={here && j === on} data-tab={of.id} title={of.name} aria-haspopup="menu" aria-expanded={menu?.place === 'tab' && menu.id === of.id}
                  onClick={() => pick(i, j)} onContextMenu={e => { e.preventDefault(); open(of.id, 'tab', {x: e.clientX, y: e.clientY}) }}
                  onKeyDown={e => {
                    if (e.key !== 'ContextMenu' && !(e.shiftKey && e.key === 'F10')) return
                    e.preventDefault()
                    const {left, bottom} = e.currentTarget.getBoundingClientRect()
                    open(of.id, 'tab', {x: left, y: bottom})
                  }}><Named of={of} open={here}/></button>}</Fragment>
          })}
          <button type="button" className="x" aria-label={say('탭 닫기') + ' · ' + about(sides[on]).name} title={tip(say('탭 닫기'), 'closeTab')} onClick={() => close(i)}><Icon name="close"/></button>
        </div>
      })}
    </div>
    <IconButton name="plus" className="newtab" label={say('새 탭')} title={tip(say('새 탭'), 'newTab')} onClick={add}/>
  </>
}
