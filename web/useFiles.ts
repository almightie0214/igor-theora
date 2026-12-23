import { useEffect, useState } from 'react'
import { useRead } from './useRead'

/** The files of a folder whose path matches. An empty folder reads nothing. */
export function useFiles(repo: string, query: string) {
  const path = repo && '/api/projects/files?repo=' + encodeURIComponent(repo) + '&q=' + encodeURIComponent(query)
  // Clear the read path immediately on a keystroke so useRead aborts the old request before the debounce.
  const [ready, setReady] = useState('')
  useEffect(() => {
    setReady('')
    if (!path) return
    const timer = setTimeout(() => setReady(path), 120)
    return () => clearTimeout(timer)
  }, [path])
  return useRead<{files: {path: string; dir?: boolean}[]}>(ready === path ? path : '', 0)
}
