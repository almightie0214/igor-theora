import { useEffect, useState } from 'react'

type Told = (repo?: string, line?: string) => void
const watching = new Set<Told>()
/** Passes on what the stream tells of a project: that a person changed its files here, or with a line, what Git and
 * its hooks print for a commit or a push. Without a project the stream broke off, and words of any may have been missed. */
export const tellProject: Told = (repo, line) => watching.forEach(told => told(repo, line))

function useTold(repo: string, told: (line?: string) => void) {
  useEffect(() => {
    const hear: Told = (of = repo, line) => { if (of === repo) told(line) }
    watching.add(hear)
    return () => { watching.delete(hear) }
  }, [repo])
}

/** Another number each time that a person has changed the files of a project here. */
export function useFilesChanged(repo: string) {
  const [n, setN] = useState(0)
  useTold(repo, line => { if (line === undefined) setN(n => n + 1) })
  return n
}

/** The last line of the commit or push under way, from what was read of it on. */
export function useGitLine(repo: string, read?: string) {
  const [last, setLast] = useState<string>()
  useTold(repo, line => { if (line !== undefined) setLast(line) })
  useEffect(() => { if (read === undefined) setLast(undefined) }, [read])
  return read === undefined ? undefined : last ?? read
}
