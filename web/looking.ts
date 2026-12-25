import { useEffect, useEffectEvent, useLayoutEffect, useSyncExternalStore, type RefObject } from 'react'
import type { Target } from './open'

/** A name that lines may follow: web/Side.tsx:12-40. */
export function fileNamed(name: string): Extract<Target, {kind: 'file'}> {
  const [, path, line, to] = /^(.*?)(?::(\d+)(?:-(\d+))?)?$/s.exec(name)!
  return {kind: 'file', path, line: Number(line) || undefined, to: Number(to) || undefined}
}

/** What the person looked at: a page of the web, or a file. */
export const seenAs = (name: string): Target => /^https?:/.test(name) ? {kind: 'web', address: name} : fileNamed(name)

/** The files that stand in the panel, by the box each is in: what the next words of its conversation call it, with the lines in sight. */
const looks = new Map<HTMLElement, {conversation: string; low: boolean; name: string}>()
const listeners = new Set<() => void>()
function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => { listeners.delete(listener) }
}

/** What the person looks at in the panel of a conversation. Of two it is the one in front. */
export function lookedAt(conversation: string) {
  const seen = [...looks.values()].filter(l => l.conversation === conversation && l.name)
  return (seen.find(l => !l.low) ?? seen[0])?.name ?? ''
}
export const useLookedAt = (conversation: string) => useSyncExternalStore(subscribe, () => lookedAt(conversation))

/** The number of the line of code at a height of the screen, or of the nearest one in a direction. */
function lineAt(rows: HTMLCollection, y: number, step: 1 | -1) {
  let low = 0, high = rows.length - 1
  while (low < high) {
    const middle = Math.ceil((low + high) / 2)
    if (rows[middle].getBoundingClientRect().top <= y) low = middle
    else high = middle - 1
  }
  for (; rows[low]; low += step) {
    const number = rows[low].querySelector<HTMLElement>('.n')?.dataset.n
    if (number) return number
  }
}
function linesIn(box: HTMLElement) {
  const rows = box.querySelector('.code .rows')?.children, {top, bottom} = rows?.[0]?.closest('.pbody')?.getBoundingClientRect() ?? {}
  if (!rows || top === undefined || bottom === undefined) return ''
  const first = lineAt(rows, top, 1), last = lineAt(rows, bottom - 1, -1)
  return first && last ? ':' + first + (last === first ? '' : '-' + last) : ''
}

/** Tells what the person looks at while a file or a page is in sight. No path is none, nor is an address longer than a message can carry. */
export function useLooking(box: RefObject<HTMLElement | null>, conversation: string, path: string, low: boolean) {
  const look = useEffectEvent(() => {
    const at = box.current!, name = path && path.length < 4000 && !at.closest('[hidden]') ? path + linesIn(at) : '', known = looks.get(at)
    if (known?.name === name && known.conversation === conversation && known.low === low) return
    looks.set(at, {conversation, low, name})
    listeners.forEach(listener => listener())
  })
  useEffect(() => look())
  useLayoutEffect(() => {
    const at = box.current!, moved = () => look(), sized = new ResizeObserver(moved)
    sized.observe(at)
    at.addEventListener('scroll', moved, {capture: true, passive: true})
    return () => {
      sized.disconnect()
      at.removeEventListener('scroll', moved, {capture: true})
      looks.delete(at)
      listeners.forEach(listener => listener())
    }
  }, [box])
}
