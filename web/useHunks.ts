import { useRef, type RefObject } from 'react'

/** Goes from one changed place to the next, down or up the page. A file that is folded opens on the way. */
export function useHunks(box: RefObject<HTMLElement | null>, open: (path: string) => void) {
  const last = useRef<{place: Element; top: number}>(undefined)
  return (by: number) => {
    const body = box.current?.querySelector('.pbody')
    if (!body) return
    const page = body.getBoundingClientRect().top, head = body.querySelector('.dh')?.clientHeight ?? 0
    const places = [...body.querySelectorAll<HTMLElement>('.hk, .df[data-open=false]')], topOf = (place: Element) => place.getBoundingClientRect().top - page - (place.matches('.hk') ? head : 0)
    // The last ones cannot come all the way up, so they are counted from the one before.
    const from = last.current?.top === body.scrollTop ? places.indexOf(last.current.place as HTMLElement) : -1
    const place = from >= 0 ? places[from + by] : by > 0 ? places.find(place => topOf(place) > 4) : places.findLast(place => topOf(place) < -4)
    if (!place) return
    if (place.dataset.file) open(place.dataset.file)
    body.scrollTop += topOf(place)
    last.current = {place, top: body.scrollTop}
    place.animate([{boxShadow: 'inset 3px 0 var(--accent-fg)'}, {boxShadow: 'inset 3px 0 transparent'}], {duration: 1200, easing: 'ease-out'})
  }
}
