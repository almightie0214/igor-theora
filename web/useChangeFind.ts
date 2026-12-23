import { useEffect, useEffectEvent, useLayoutEffect, useMemo, useRef, useState, type RefObject } from 'react'
import { hunksOf, placesIn, type ChangedFile } from './comparison'
import type { CodeLine } from './Code'
import type { Known } from './useFileChanges'

interface Hit { path: string; line: CodeLine; from: number }
const keyOf = ({path, line, from}: Hit) => [path, line.kind, line.n, from].join('\n')

/** Finds words in the lines of a change, in the files that have been read. `open` brings a file into sight. */
export function useChangeFind(box: RefObject<HTMLElement | null>, files: ChangedFile[], known: Record<string, Known>, words: string, open: (path: string) => void) {
  const hits = useMemo(() => files.flatMap(({path}): Hit[] => {
    const change = known[path]?.change
    return words && change ? hunksOf(change).hunks.flat().flatMap(line => line.kind === 'h' ? [] : placesIn(line.text, words).map(from => ({path, line, from}))) : []
  }), [files, known, words])
  const [chosen, choose] = useState(''), at = hits.findIndex(hit => keyOf(hit) === chosen)
  const seek = useRef(false)
  function go(to: number) {
    choose(keyOf(hits[to]))
    open(hits[to].path)
    seek.current = true
  }
  // It begins at the first one as soon as one is there.
  const begin = useEffectEvent(() => go(0))
  const some = hits.length > 0
  useEffect(() => { if (some) begin() }, [words, some])
  useLayoutEffect(() => {
    const mark = seek.current && box.current?.querySelector('mark.here')
    if (!mark) return
    seek.current = false
    const body = mark.closest('.pbody')!, code = mark.closest('.code')!
    const place = mark.getBoundingClientRect(), page = body.getBoundingClientRect(), side = code.getBoundingClientRect()
    if (place.top < page.top + 40 || place.bottom > page.bottom - 20) body.scrollTop += place.top - page.top - page.height / 2
    if (place.left < side.left + 70 || place.right > side.right) code.scrollLeft += place.left - side.left - side.width / 2
  })
  return {count: hits.length, at, hit: hits[at] as Hit | undefined, step: (by: number) => { if (some) go(at < 0 ? 0 : (at + by + hits.length) % hits.length) }}
}
