import { useState } from 'react'

const kept = new Map<string, unknown>()
/** State that is there again when its part of the screen comes back, as long as this page lives. */
export function useKept<T>(key: string, first: T): [T, (next: T) => void] {
  const [, draw] = useState(0)
  return [kept.has(key) ? kept.get(key) as T : first, next => { kept.set(key, next); draw(n => n + 1) }]
}
