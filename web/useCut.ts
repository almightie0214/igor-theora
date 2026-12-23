import { useState, type KeyboardEvent, type PointerEvent, type RefObject } from 'react'
import { readPreference, savePreference } from './layout'

/** How a box is shared by two parts, in percent, which the browser keeps, and what the line between them answers to: dragging, the arrow
 * keys, and a double press, which halves it. The share is that of the part on the left, or of the lower one. Neither gets smaller than `least`. */
export function useCut(key: string, box: RefObject<HTMLElement | null>, upright: boolean, least: number, name: string, title: string) {
  const [cut, setCut] = useState(() => Number(readPreference(key)) || 50)
  const [held, setHeld] = useState(false)
  function resize(value: number) {
    const size = upright ? box.current!.clientWidth : box.current!.clientHeight, low = Math.min(50, 100 * least / size), next = Math.round(10 * Math.max(low, Math.min(100 - low, value))) / 10
    setCut(next)
    savePreference(key, String(next))
  }
  /** Where the pointer is, as a share. */
  const share = (at: {clientX: number; clientY: number}) => {
    const {left, width, bottom, height} = box.current!.getBoundingClientRect()
    return upright ? 100 * (at.clientX - left) / width : 100 * (bottom - at.clientY) / height
  }
  return {cut, share, line: {
    className: held ? 'cut-line held' : 'cut-line', role: 'separator', tabIndex: 0, 'aria-label': name, title,
    'aria-orientation': upright ? 'vertical' as const : 'horizontal' as const, 'aria-valuemin': 0, 'aria-valuemax': 100, 'aria-valuenow': Math.round(cut),
    onDoubleClick: () => resize(50),
    onKeyDown(e: KeyboardEvent) {
      const by = {ArrowRight: 2, ArrowLeft: -2, ArrowUp: 2, ArrowDown: -2}[e.key]
      if (!by || upright !== (e.key === 'ArrowRight' || e.key === 'ArrowLeft')) return
      e.preventDefault()
      resize(cut + by)
    },
    onPointerDown(e: PointerEvent<HTMLElement>) {
      if (e.button !== 0 || !e.isPrimary) return
      // No text is chosen on the way of the pointer, and the line still takes the focus for the arrow keys.
      e.preventDefault()
      e.currentTarget.focus({preventScroll: true})
      e.currentTarget.setPointerCapture(e.pointerId)
      setHeld(true)
    },
    onPointerMove(e: PointerEvent) { if (held) resize(share(e)) },
    onLostPointerCapture() { setHeld(false) },
  }}
}
