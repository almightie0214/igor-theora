import { useLayoutEffect, type RefObject } from 'react'

/** How far down each thing in the panel was scrolled, as long as this page lives. */
const tops = new Map<string, number>()
/** What is asked for anew starts where it was asked for. */
export const forgetTop = (item: string) => tops.delete(item)

/** Brings what stands in the panel back to where it was left, once enough of it has been read. */
export function useScrolled(box: RefObject<HTMLElement | null>, item: string) {
  useLayoutEffect(() => {
    const view = box.current!
    let back = tops.get(item)
    const restore = () => {
      const body = back !== undefined && view.querySelector<HTMLElement>('.pbody')
      if (!body) return
      body.scrollTop = back!
      if (Math.abs(body.scrollTop - back!) < 2) back = undefined
    }
    const keep = (e: Event) => { const body = e.target as Element; if (back === undefined && body.matches('.pbody')) tops.set(item, body.scrollTop) }
    const stop = () => { back = undefined }
    const change = new MutationObserver(restore), late = setTimeout(stop, 2000)
    change.observe(view, {childList: true, subtree: true})
    restore()
    view.addEventListener('scroll', keep, true)
    for (const event of ['wheel', 'pointerdown', 'keydown']) view.addEventListener(event, stop, {passive: true})
    return () => {
      clearTimeout(late)
      change.disconnect()
      view.removeEventListener('scroll', keep, true)
      for (const event of ['wheel', 'pointerdown', 'keydown']) view.removeEventListener(event, stop)
    }
  }, [item])
}
