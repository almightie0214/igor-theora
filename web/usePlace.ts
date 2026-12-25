import { useEffectEvent, useLayoutEffect, useRef, type RefObject } from 'react'

/** The message at the top of a conversation the person left, how far it was from there, and the latest words there were. */
interface Place { id: number; off: number; last: number }

// Those left somewhere before their end, as long as the page lives. The number of a message stays right where a distance
// in pixels would not: the screen can have another width when the person comes back.
const places = new Map<string, Place>()

/** Brings the person back to where they were in a conversation when it comes in sight again. What is drawn late above that
 * place does not move it, until the person does something there. Returns the place that is held so. */
export function usePlace(conversation: string, {chat, bottom, shown, last, first, free, load}: {
  chat: RefObject<HTMLDivElement | null>; /** Whether the conversation follows its end. */ bottom: RefObject<boolean>
  shown: boolean; /** The latest words and the first item read. */ last: number; first: number
  /** Nothing else says where to be: no address, no search and no news. */
  free: boolean; /** Reads what came before the first item. */ load: () => void
}) {
  const held = useRef<Place & {put?: true}>(undefined)
  const top = () => chat.current!.getBoundingClientRect().top
  const keep = useEffectEvent(() => {
    const at = top(), node = !bottom.current && [...chat.current!.querySelectorAll<HTMLElement>('[data-at^="item-"]')].find(node => node.getBoundingClientRect().bottom > at + 4)
    const place = held.current ?? (node ? {id: Number(node.dataset.at!.slice(5)), off: node.getBoundingClientRect().top - at} : undefined)
    if (place) places.set(conversation, {id: place.id, off: place.off, last})
  })
  const back = useEffectEvent(() => {
    const place = places.get(conversation)
    if (!place) return
    places.delete(conversation)
    bottom.current = !free || place.last !== last
    if (!bottom.current) held.current = place
  })
  const put = useEffectEvent(() => {
    const place = held.current
    if (!place) return
    const node = chat.current!.querySelector('[data-at="item-' + place.id + '"]')
    if (!node && place.id < first) return load()
    held.current = node && free && !(place.put && bottom.current) ? {...place, put: true} : undefined
    if (!held.current) return
    // It stood at its end while the rest was read.
    bottom.current = false
    chat.current!.scrollTop += node!.getBoundingClientRect().top - top() - place.off
  })
  useLayoutEffect(() => {
    if (!shown) return
    back()
    return () => keep()
  }, [shown])
  useLayoutEffect(() => { put() }, [shown, first])
  useLayoutEffect(() => {
    const box = chat.current!, stage = box.parentElement!, resize = new ResizeObserver(() => put()), acts = ['wheel', 'touchmove', 'pointerdown', 'keydown']
    const letGo = () => { held.current = undefined }
    resize.observe(box.firstElementChild!)
    for (const kind of acts) stage.addEventListener(kind, letGo, {passive: true, capture: true})
    return () => {
      resize.disconnect()
      for (const kind of acts) stage.removeEventListener(kind, letGo, true)
    }
  }, [])
  return held
}
