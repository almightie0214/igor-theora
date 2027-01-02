import { useLayoutEffect, type RefObject } from 'react'

/** Where something is in the box that holds it, counted from the box's upper left corner. */
export interface Bounds { left: number; right: number; top: number; bottom: number }
/** Turns where something is in the window into where it is in a box. */
export function boundsIn(box: Element, {left, right, top, bottom}: Bounds): Bounds {
  const corner = box.getBoundingClientRect()
  return {left: left - corner.left, right: right - corner.left, top: top - corner.top, bottom: bottom - corner.top}
}

/** Where a thing stands to what it is about: over it or under it, and on the other side when that one has no room. 'foot' keeps away from words a finger selected, which a phone
 * puts its own menu and handles beside: at the foot of the box, or at its top when the words reach down there. */
export type Stand = 'over' | 'under' | 'foot'

// What is left free to the edge of the box and to what the thing is about, and at the top for a line that can lie there: the word being answered, the search, or the name of a file.
const edge = 8, gap = 8, line = 52
// What a phone takes beside selected words: a handle under their end, and its menu over them, or under them when they begin at the top.
const handle = 28, menu = 80

function topOf({top, bottom}: Bounds, stand: Stand, high: number, room: number) {
  const over = top - gap - high, under = bottom + gap, low = room - edge - high
  if (stand !== 'foot') {
    const [wanted, other] = stand === 'over' ? [over, under] : [under, over]
    return wanted >= edge && wanted <= low ? wanted : other
  }
  const begins = top < handle, free = begins || top - menu > line + high
  return free && bottom + (begins ? menu : handle) > low ? line : low
}

/** Puts something that floats by what it is about, and keeps it whole inside the box that holds both, however large it is. Without `at` it stays where the page has it. */
export function useBeside(thing: RefObject<HTMLElement | null>, at: Bounds | undefined, stand: Stand) {
  useLayoutEffect(() => {
    const el = thing.current
    if (!el || !at) return
    const box = el.offsetParent ?? el.parentElement!
    const put = () => {
      const {offsetWidth: wide, offsetHeight: high} = el, {clientWidth, clientHeight} = box
      const inside = (from: number, size: number, room: number) => Math.round(Math.max(edge, Math.min(from, room - edge - size))) + 'px'
      el.style.left = inside(((stand === 'foot' ? clientWidth : at.left + at.right) - wide) / 2, wide, clientWidth)
      el.style.top = inside(topOf(at, stand, high, clientHeight), high, clientHeight)
    }
    put()
    const sized = new ResizeObserver(put)
    sized.observe(el)
    sized.observe(box)
    return () => sized.disconnect()
  }, [at, stand])
}
