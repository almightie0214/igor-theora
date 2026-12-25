import { useEffect, useState } from 'react'

/** What was typed, once typing has stopped for a moment. */
export function useSettled(value: string, after = 200) {
  const [settled, setSettled] = useState(value)
  useEffect(() => {
    const timer = setTimeout(() => setSettled(value), after)
    return () => clearTimeout(timer)
  }, [value, after])
  return settled
}
