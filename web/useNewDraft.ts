import { useEffect, useMemo, useState, useSyncExternalStore } from 'react'
import { hasWords, startOf } from './draft'

/** Where the words of a new conversation are written. */
export const startPath = (number: number) => number ? '/new/' + number : '/'

/** The words for the new conversation the address names, or for one about a Task. The address follows the number the
 * server gives them, so a reload finds them again. */
export function useNewDraft(number: number, task: string, shown: boolean, readdress: (path: string) => void) {
  // The words keep their box when their number changes; another box comes with another address or when one is asked for.
  const [asked, setAsked] = useState(0)
  const draft = useMemo(() => startOf(number, task), [number, task, asked])
  const kept = useSyncExternalStore(draft.subscribe, () => draft.number)
  const start = useSyncExternalStore(draft.subscribe, () => draft.read().start)
  useEffect(() => { if (shown && !task && kept !== number) readdress(startPath(kept)) }, [kept, number, shown])
  return {draft, start,
    /** An empty box, in the folder if one is given. Words the server does not have yet go there first, so the list has them. */
    async empty(repo?: string) {
      const last = startOf(0)
      if (hasWords(last.read().words)) await last.settle()
      const next = startOf(0)
      if (!hasWords(next.read().words)) next.restart(repo)
      setAsked(n => n + 1)
      return next
    }}
}
