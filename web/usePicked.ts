import { useState, type KeyboardEvent, type MouseEvent, type RefObject } from 'react'

/** The lines the person chose, on one side of a change. `at` is the one they began with. */
export interface Picked { from: number; to: number; at: number; deleted: boolean }

const numberOf = (at: Element | null) => at?.closest('.l')?.querySelector<HTMLElement>('.n')

/** Choosing lines by their numbers: a press takes one, a drag or Shift more of them, and the arrows go from one to the next. */
export function usePicked(box: RefObject<HTMLElement | null>) {
  const [picked, pick] = useState<Picked>(), [dragged, setDragged] = useState(false)
  /** Takes the line of a number, alone or with those up to the first one. */
  function take(number: HTMLElement, more: boolean) {
    const n = Number(number.dataset.n), deleted = number.parentElement!.classList.contains('d')
    getSelection()?.removeAllRanges()
    pick(now => {
      if (more && now) return now.deleted === deleted ? {...now, from: Math.min(now.at, n), to: Math.max(now.at, n)} : now
      return now && now.from === n && now.to === n && now.deleted === deleted ? undefined : {from: n, to: n, at: n, deleted}
    })
  }
  function onMouseDown(e: MouseEvent) {
    const number = (e.target as Element).closest<HTMLElement>('.n')
    if (!number || e.button) return
    // The words of the lines are not selected on the way.
    e.preventDefault()
    number.focus({preventScroll: true})
    const touch = matchMedia('(pointer: coarse)').matches
    take(number, e.shiftKey || touch)
    if (touch) return setDragged(false)
    setDragged(true)
    let last: HTMLElement | null | undefined = number
    const move = (e: globalThis.MouseEvent) => {
      if (!e.buttons) return end()
      const over = numberOf(document.elementFromPoint(e.clientX, e.clientY))
      if (over && over !== last && box.current?.contains(over)) take(last = over, true)
    }
    const end = () => {
      removeEventListener('mousemove', move)
      removeEventListener('mouseup', end)
      setDragged(false)
    }
    addEventListener('mousemove', move)
    addEventListener('mouseup', end)
  }
  function onKeyDown(e: KeyboardEvent) {
    const number = (e.target as Element).closest<HTMLElement>('.n')
    if (e.key === 'Escape' && picked && !e.defaultPrevented) { e.preventDefault(); return pick(undefined) }
    if (!number || e.ctrlKey || e.metaKey || e.altKey) return
    if (e.key === 'Enter' || e.key === ' ') take(number, e.shiftKey)
    else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      const all = [...box.current!.querySelectorAll<HTMLElement>('.n:not(.twin)')], next = all[all.indexOf(number) + (e.key === 'ArrowDown' ? 1 : -1)]
      next?.focus()
      if (next && e.shiftKey) take(next, true)
    } else return
    e.preventDefault()
  }
  return {picked, dragged, drop: () => pick(undefined), keys: {onMouseDown, onKeyDown}}
}
