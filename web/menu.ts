import { useEffect, useRef, useState, type KeyboardEvent } from 'react'

/** A drop-down menu: opens on its button, focuses the current item, moves with arrows,
 * Home and End, and closes on Escape (back to the button) or a press outside. */
export function useMenu<T extends HTMLElement = HTMLDivElement>() {
  const [show, setShow] = useState(false)
  const box = useRef<T>(null)
  useEffect(() => {
    if (!show) return
    box.current?.querySelector<HTMLElement>('[role=menuitem][aria-current=true], [role=menuitem]')?.focus()
    const outside = (e: PointerEvent) => { if (!box.current?.contains(e.target as Node)) setShow(false) }
    document.addEventListener('pointerdown', outside)
    return () => document.removeEventListener('pointerdown', outside)
  }, [show])
  function onKeyDown(e: KeyboardEvent) {
    const items = [...box.current!.querySelectorAll<HTMLElement>('[role=menuitem]')]
    const at = items.indexOf(document.activeElement as HTMLElement)
    const to = {ArrowDown: at + 1, ArrowUp: at - 1 + items.length, Home: 0, End: items.length - 1}[e.key]
    if (e.key === 'Escape') {
      e.preventDefault(); setShow(false)
      box.current?.querySelector<HTMLElement>('[aria-haspopup=menu]')?.focus()
    } else if (to !== undefined && items.length) {
      e.preventDefault(); items[to % items.length].focus()
    }
  }
  return {show, setShow, box, onKeyDown}
}
