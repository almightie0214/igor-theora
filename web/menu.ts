import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type MouseEvent, type PointerEvent as ReactPointerEvent, type RefObject } from 'react'

/** A drop-down menu: opens on its button, focuses the current item, moves with arrows,
 * Home and End, and closes on Escape (back to the button) or a press outside. */
export function useMenu<T extends HTMLElement = HTMLDivElement>(open = false) {
  const [show, setShow] = useState(open)
  const box = useRef<T>(null)
  useEffect(() => {
    if (!show) return
    const first = box.current?.querySelector<HTMLElement>('[role^=menuitem]:is([aria-current=true], [aria-checked=true])') ?? box.current?.querySelector<HTMLElement>('[role^=menuitem]')
    first?.focus()
    const outside = (e: PointerEvent) => { if (!box.current?.contains(e.target as Node)) setShow(false) }
    document.addEventListener('pointerdown', outside)
    return () => document.removeEventListener('pointerdown', outside)
  }, [show])
  function onKeyDown(e: KeyboardEvent) {
    const items = [...box.current!.querySelectorAll<HTMLElement>('[role^=menuitem], [role=menu] input')]
    const at = items.indexOf(document.activeElement as HTMLElement)
    const to = {ArrowDown: at + 1, ArrowUp: at - 1 + items.length, ...!(e.target instanceof HTMLInputElement) && {Home: 0, End: items.length - 1}}[e.key]
    if (e.key === 'Escape') {
      e.preventDefault(); setShow(false)
      box.current?.querySelector<HTMLElement>('[aria-haspopup=menu]')?.focus()
    } else if (to !== undefined && items.length) {
      e.preventDefault(); items[to % items.length].focus()
    }
  }
  return {show, setShow, box, onKeyDown}
}

/** Closes something that covers part of the page on Escape, after what floats inside it had the key. */
export function useEscape(open: boolean, close: () => void) {
  const latest = useRef(close)
  latest.current = close
  useEffect(() => {
    if (!open) return
    const key = (e: globalThis.KeyboardEvent) => {
      if (e.key !== 'Escape' || e.defaultPrevented || e.isComposing) return
      e.preventDefault()
      latest.current()
    }
    document.addEventListener('keydown', key)
    return () => document.removeEventListener('keydown', key)
  }, [open])
}

export interface Point { x: number; y: number }

/** Puts the menu in the box where it was asked for, inside the window. It closes when the list it is about moves or the focus leaves. */
export function useFloating(show: boolean, box: RefObject<HTMLElement | null>, point: Point, list: () => Element | null | undefined, close: () => void) {
  useLayoutEffect(() => {
    const menu = show && box.current?.querySelector<HTMLElement>('[role=menu]')
    if (!menu) return
    // What it shows may be read after it opened and make it longer.
    const place = () => {
      menu.style.left = Math.max(4, Math.min(point.x, innerWidth - menu.offsetWidth - 4)) + 'px'
      menu.style.top = Math.max(4, Math.min(point.y, innerHeight - menu.offsetHeight - 4)) + 'px'
    }
    place()
    const size = new ResizeObserver(place)
    size.observe(menu)
    const scroller = list()
    const focus = (e: FocusEvent) => { if (!box.current?.contains(e.target as Node)) close() }
    scroller?.addEventListener('scroll', close)
    window.addEventListener('resize', close)
    document.addEventListener('focusin', focus)
    return () => {
      size.disconnect()
      scroller?.removeEventListener('scroll', close)
      window.removeEventListener('resize', close)
      document.removeEventListener('focusin', focus)
    }
  })
}

/** Right click, and a finger that rests half a second where it is. The click that ends such a press does nothing. */
export function useLongPress<T extends HTMLElement>(open: (pressed: T, x: number, y: number) => void) {
  const press = useRef<{timer: number; x: number; y: number} | null>(null)
  const suppressClick = useRef(false)
  function cancel() {
    if (press.current) window.clearTimeout(press.current.timer)
    press.current = null
  }
  useEffect(() => cancel, [])
  function start(e: ReactPointerEvent<T>) {
    cancel()
    suppressClick.current = false
    if (e.pointerType !== 'touch') return
    const {currentTarget, clientX: x, clientY: y} = e
    const timer = window.setTimeout(() => {
      press.current = null
      suppressClick.current = true
      open(currentTarget, x, y)
    }, 500)
    press.current = {timer, x, y}
  }
  function move(e: ReactPointerEvent) {
    const p = press.current
    if (p && Math.hypot(e.clientX - p.x, e.clientY - p.y) > 4) {
      cancel()
      suppressClick.current = true
    }
  }
  function contextMenu(e: MouseEvent<T>) {
    e.preventDefault()
    const touching = press.current !== null
    cancel()
    if (suppressClick.current) return
    suppressClick.current = touching
    open(e.currentTarget, e.clientX, e.clientY)
  }
  return {suppressClick, cancel, start, move, contextMenu}
}

/** A button with a secondary menu opened by right click, long press or keyboard. */
export function useContextMenu<T extends HTMLElement = HTMLSpanElement>(open: (e: MouseEvent) => void) {
  const {show, setShow, box, onKeyDown} = useMenu<T>()
  const [point, setPoint] = useState({x: 0, y: 0})
  const touch = useLongPress(menu)
  useFloating(show, box, point, () => box.current?.closest('.chat'), () => setShow(false))
  function menu(button: HTMLButtonElement, x?: number, y?: number) {
    const rect = button.getBoundingClientRect()
    setPoint({x: x ?? rect.left, y: y ?? rect.bottom})
    setShow(true)
  }
  function choose(action: () => void) {
    touch.suppressClick.current = false
    setShow(false)
    box.current?.querySelector<HTMLElement>('[aria-haspopup=menu]')?.focus({preventScroll: true})
    action()
  }
  const trigger = {
    'aria-haspopup': 'menu' as const,
    'aria-expanded': show,
    onPointerDown: touch.start, onPointerMove: touch.move, onPointerUp: touch.cancel, onPointerCancel: touch.cancel,
    onClick(e: MouseEvent<HTMLButtonElement>) {
      if (touch.suppressClick.current) {e.preventDefault(); touch.suppressClick.current = false; return}
      setShow(false)
      open(e)
    },
    onContextMenu: touch.contextMenu,
    onKeyDown(e: KeyboardEvent<HTMLButtonElement>) {
      touch.suppressClick.current = false
      if (e.key === 'ContextMenu' || (e.shiftKey && e.key === 'F10')) {
        e.preventDefault()
        menu(e.currentTarget)
      }
    },
  }
  return {show, box, trigger, choose, onKeyDown(e: KeyboardEvent) {
    if (!show) return
    if (e.key === 'Escape') e.stopPropagation()
    onKeyDown(e)
  }}
}
