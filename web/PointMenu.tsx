import { useEffect, useRef, useState, useSyncExternalStore, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { Icon, type Shape } from './icons'
import { useFloating, useMenu, type Point } from './menu'
import { toastFailure } from './Toast'

/** A line of a menu, with what stands at its end. */
export interface Line { name: string; icon?: Shape; side?: ReactNode; chosen?: boolean; /** It cannot be taken now. The note says why. */ off?: boolean; /** Another menu can open where this one was. */ run: (at: Point) => unknown }

export const MenuLine = ({name, icon, side, chosen, off, press}: Omit<Line, 'run'> & {press: () => void}) => <button type="button" role={chosen === undefined ? 'menuitem' : 'menuitemradio'} aria-checked={chosen} disabled={off} onClick={press}>
  {icon ? <Icon name={icon}/> : <svg className="i" width="16" height="16"/>}<span className="tt">{name}</span>{(side || chosen) && <span className="r">{side}{chosen && <Icon name="check"/>}</span>}</button>

interface Open { /** Another one each time, also in the same place. */ n: number; name: string; at: Point; groups: Line[][]; note?: string }
let shown: Open | undefined, opened = 0
const listeners = new Set<() => void>()
function show(next?: Open) {
  shown = next
  listeners.forEach(listener => listener())
}
const subscribe = (listener: () => void) => { listeners.add(listener); return () => { listeners.delete(listener) } }

/** Opens a menu where the pointer is, about what the name says, with a note over it. Groups without lines are left out, and without any there is no menu. */
export function openMenu(name: string, at: Point, groups: Line[][], note?: string) {
  const lines = groups.filter(group => group.length)
  if (lines.length) show({n: ++opened, name, at, groups: lines, note})
}
/** Opens it under what was pressed. */
export function openUnder(pressed: Element, name: string, groups: Line[][], note?: string) {
  const {left, top, bottom} = pressed.getBoundingClientRect()
  openMenu(name, {x: left, y: bottom + 4, above: top - 4}, groups, note)
}

/** The one such menu of the window. */
export function PointMenu() {
  const open = useSyncExternalStore(subscribe, () => shown)
  const menu = open && <Opened key={open.n} {...open}/>, window = [...document.querySelectorAll('dialog[open]')].at(-1)
  // Nothing outside a window that is open over the page can be seen or pressed.
  return menu && window ? createPortal(menu, window) : menu
}
function Opened({name, at, groups, note}: Open) {
  const [sheet] = useState(() => matchMedia('(hover: none), (max-width: 759.98px)').matches)
  const {show: stays, setShow, box, onKeyDown} = useMenu(true)
  // What had the focus has it again when the menu closes.
  const before = useRef(document.activeElement as HTMLElement | null)
  useEffect(() => { if (!stays) show() }, [stays])
  useEffect(() => {
    // What the menu is about moves away under it.
    const moved = (e: Event) => { if (!box.current?.contains(e.target as Node)) setShow(false) }
    document.addEventListener('scroll', moved, true)
    return () => document.removeEventListener('scroll', moved, true)
  }, [])
  useFloating(stays, box, at, () => null, () => setShow(false))
  const back = () => before.current?.focus({preventScroll: true})
  // It begins at once: a browser lets a page write to the clipboard only while the press lasts.
  async function choose(run: Line['run']) {
    show()
    back()
    try { await run(at) } catch (e) { toastFailure(e) }
  }
  return <div ref={box} onKeyDown={e => { onKeyDown(e); if (e.key === 'Escape') back() }}>
    <div className={'menu on card rowmenu' + (sheet ? ' sheetpop' : '')} role="menu" aria-label={name}>
      {sheet && <div className="about">{name}</div>}
      {note && <div className="note">{note}</div>}
      {groups.flatMap((group, i) => [i > 0 && <hr key={i}/>, ...group.map(({run, ...line}) => <MenuLine key={line.name} {...line} press={() => choose(run)}/>)])}
    </div>
  </div>
}
