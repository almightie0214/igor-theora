import { useEffect, useLayoutEffect, useRef, useSyncExternalStore, type ReactNode, type SyntheticEvent } from 'react'
import { lookNow } from './look'

interface Tip { at: DOMRect; words: ReactNode; look?: 'code-tip' | 'peek' | 'peek sum'; beside?: boolean }

let shown: Tip | undefined
let timer: ReturnType<typeof setTimeout> | undefined
const listeners = new Set<() => void>()
const subscribe = (listener: () => void) => { listeners.add(listener); return () => { listeners.delete(listener) } }
function set(tip?: Tip) {
  clearTimeout(timer)
  if (shown === tip) return
  shown = tip
  listeners.forEach(listener => listener())
}
export function showTip(tip: Tip, wait = 0) {
  if (!wait) return set(tip)
  set()
  timer = setTimeout(() => set(tip), wait)
}
export const hideTip = () => set()
/** The handlers of an element with a tooltip of its own, shown at once. The search for a title below must not see the event.
 * Under a finger the tooltip comes with the tap and stays until the next one. */
export function ownTip(words: ReactNode, more?: Pick<Tip, 'look' | 'beside'>) {
  const show = (e: SyntheticEvent) => { e.stopPropagation(); showTip({at: e.currentTarget.getBoundingClientRect(), words, ...more}) }
  return {onPointerOver: show, onPointerLeave: hideTip, onClick: show}
}

/** The page's one tooltip. It shows any element's title in place of the browser's own, which comes late and small. */
export function Tips() {
  const tip = useSyncExternalStore(subscribe, () => shown)
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => {
    // The browser would show the title beside this one, so the element goes without while the pointer rests on it.
    let held: {el: HTMLElement; title: string} | undefined
    function over(e: PointerEvent) {
      const el = e.pointerType === 'mouse' ? (e.target as Element).closest?.<HTMLElement>('[title]:not(iframe)') : null
      if (el === held?.el) return
      if (held && !held.el.title) held.el.title = held.title
      held = undefined
      if (!el?.title) return hideTip()
      held = {el, title: el.title}
      el.title = ''
      const {title} = held
      set()
      // It would say what is painted over.
      if (lookNow().hide && (el.closest('.priv') || el.querySelector('.priv'))) return
      timer = setTimeout(() => { if (el.isConnected) showTip({at: el.getBoundingClientRect(), words: title, beside: el.matches('[role=option]')}) }, 280)
    }
    document.addEventListener('pointerover', over)
    for (const event of ['pointerdown', 'keydown', 'wheel', 'blur']) window.addEventListener(event, hideTip, {capture: true, passive: true})
    return () => {
      document.removeEventListener('pointerover', over)
      for (const event of ['pointerdown', 'keydown', 'wheel', 'blur']) window.removeEventListener(event, hideTip, {capture: true})
    }
  }, [])
  useLayoutEffect(() => {
    const el = box.current
    if (!tip || !el) return
    // In the top layer it covers the windows and menus it explains.
    el.showPopover?.()
    const {offsetWidth: w, offsetHeight: h} = el, r = tip.at, edge = 6
    const beside = tip.beside && r.right + 12 + w < innerWidth
    el.style.left = (beside ? r.right + 12 : Math.max(edge, Math.min(r.left + r.width / 2 - w / 2, innerWidth - w - edge))) + 'px'
    el.style.top = (beside ? Math.min(r.top, innerHeight - h - edge) : r.top - h - 7 > 4 ? r.top - h - 7 : r.bottom + 7) + 'px'
  }, [tip])
  return tip && <div ref={box} popover="manual" role="tooltip" className={'tip ' + (tip.look ?? '')}>{tip.words}</div>
}
