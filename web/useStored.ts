import { useState } from 'react'
import { readPreference, savePreference } from './layout'

/** What this device alone remembers, such as which groups are folded. */
export function useStored<T>(key: string, first: T) {
  const [value, setValue] = useState<T>(() => {
    const kept = readPreference(key)
    return kept === null ? first : JSON.parse(kept)
  })
  return [value, (next: T) => { setValue(next); savePreference(key, JSON.stringify(next)) }] as const
}
