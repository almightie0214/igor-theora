import { useEffect, useEffectEvent, useRef, useState } from 'react'
import { conversationEndpoint } from './api'
import { readScreen } from './route'
import type { Job } from './Sandbox'
import { useRead } from './useRead'

/** shell: its kind, by id. running: the first of what it started that still runs, or hidden when nobody can tell. end: why the shell ended, with its exit code when that is not 0. */
export interface Shell { n: number; name: string; shell: string; running?: string; hidden?: true; end?: string; exit?: number }
/** GET /api/conversations/{id}/terminals. front is the last command a turn waited for. run is the console run the numbers are from. */
export interface Terminals { tabs: Shell[]; background: Job[]; front?: Job | null; run: string }
/** The shells of a conversation and the commands of its assistant. */
export interface Shells { run: string; shells: Shell[]; jobs: Job[] }

/** Reads them while the panel shows one or lists them. `open` are those in the panel, and `lost` takes out the ones that are gone. */
export function useShells(conversation: string, wanted: boolean, version: string, open: string[], lost: (gone: (item: string) => boolean) => void): Shells | undefined {
  const data = useRead<Terminals>(conversation && wanted ? conversationEndpoint(conversation) + '/terminals' : '', version)?.data
  const [now, setNow] = useState<Shells>(), last = useRef<Shells>(undefined)
  const take = useEffectEvent(({tabs, background, front, run}: Terminals) => {
    const was = last.current?.run === run ? last.current : undefined, listed = [...background, ...front && !background.some(j => j.n === front.n) ? [front] : []]
    // One the turn waited for leaves the list when the next takes its place. What it printed stays on the screen, and so does its name.
    const past = was?.jobs.filter(j => !listed.some(l => l.n === j.n) && open.some(item => readScreen(item).job === j.n)) ?? []
    last.current = {run, shells: tabs, jobs: [...listed, ...past.map(j => ({...j, ended_at: j.ended_at || 'gone'}))]}
    setNow(last.current)
    lost(item => {
      const at = readScreen(item)
      if (at.conversation !== conversation || !at.shell && !at.job) return false
      if (at.run !== run) return true
      if (at.job) return !last.current!.jobs.some(j => j.n === at.job)
      // One that was just opened can be missing from a list that was read before.
      return !tabs.some(s => s.n === at.shell) && (!was || was.shells.some(s => s.n === at.shell))
    })
  })
  useEffect(() => { if (data) take(data) }, [data])
  return data && now
}
