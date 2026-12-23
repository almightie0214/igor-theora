import { useEffect, useRef, useState } from 'react'
import { errorText, request } from './api'
import type { ChangedFile, FileChange } from './comparison'

export interface Known { sum: string; change?: FileChange; error?: string }

/** What happened to the files that are wanted, some at a time in their order, each read again only when it has changed.
 * What was read before stays until then. */
export function useFileChanges(address: string, files: ChangedFile[], wanted: (path: string) => boolean) {
  const [read, setRead] = useState<{address: string; known: Record<string, Known>}>({address, known: {}}), known = read.address === address ? read.known : {}
  const busy = useRef(new Set<string>())
  useEffect(() => {
    for (const {path, sum} of files) {
      const reading = address + '&' + new URLSearchParams({file: path})
      if (busy.current.size >= 3) return
      if (!wanted(path) || known[path]?.sum === sum || busy.current.has(reading)) continue
      busy.current.add(reading)
      void request<FileChange>(reading).then(change => ({change}), (e: unknown) => ({error: errorText(e)})).then(got => {
        busy.current.delete(reading)
        setRead(was => {
          const known = was.address === address ? was.known : {}
          return {address, known: {...known, [path]: {change: known[path]?.change, ...got, sum}}}
        })
      })
    }
  })
  return known
}
