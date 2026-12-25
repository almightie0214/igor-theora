import { useRef, useState } from 'react'
import type { Item } from './attention'
import { useEscape } from './menu'

type Place = 'side' | 'now'
interface Press { ctrlKey: boolean; metaKey: boolean; shiftKey: boolean }

/** The rows picked for one act on all of them. Ctrl adds one and Shift all up to it; once any was picked a plain press picks too. */
export function usePicks(items: Item[], shown: string[]) {
  const [picked, setPicked] = useState<string[]>()
  // Where a press with Shift counts from: the row pressed last, or the one on the screen.
  const last = useRef('')
  const end = () => setPicked(undefined)
  useEscape(!!picked, end)
  return {
    picking: !!picked, end, rows: picked ? items.filter(i => picked.includes(i.id)) : [],
    pick: (id: string) => { last.current = id; setPicked([...picked ?? [], id]) },
    /** Says whether the press picked the row instead of opening it. */
    press(id: string, place: Place, {ctrlKey, metaKey, shiftKey}: Press) {
      // A Task goes with its conversation, and an error of the app has nothing to be done to it here.
      const can = (id?: string) => items.some(i => i.id === id && (i.chat || i.task))
      const one = ctrlKey || metaKey
      if (!can(id) || !picked && !one && !shiftKey) { last.current = id; return false }
      if (shiftKey) {
        const ids = [...document.querySelectorAll<HTMLElement>(place === 'side' ? '[data-row]' : '[data-now]')].map(row => row.dataset.row ?? row.dataset.now!).filter(can)
        const to = ids.indexOf(id), from = ids.indexOf(last.current || shown[0])
        if (from < 0) last.current = id
        setPicked([...new Set([...picked ?? [], ...ids.slice(from < 0 ? to : Math.min(from, to), Math.max(from, to) + 1)])])
      } else {
        last.current = id
        const next = picked?.includes(id) ? picked.filter(other => other !== id) : [...picked ?? [], id]
        setPicked(next.length || !one ? next : undefined)
      }
      return true
    },
  }
}
