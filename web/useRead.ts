import { useEffect, useRef, useState } from 'react'
import { request } from './api'

// Keep one read in flight per resource. An event during a read schedules a fresh snapshot.
export function useRead<T>(path: string, version: string | number, read = request<T>) {
  const [snapshot, setSnapshot] = useState<{ path: string; data?: T; error?: string }>()
  const reload = useRef<() => void>(() => {})
  useEffect(() => {
    if (!path) return
    const controller = new AbortController()
    let reading = false
    let again = false
    async function load() {
      if (reading) { again = true; return }
      reading = true
      do {
        again = false
        try {
          const data = await read(path, undefined, controller.signal)
          if (!controller.signal.aborted) setSnapshot({ path, data })
        } catch (e) {
          if (!controller.signal.aborted) setSnapshot(last => ({
            path, data: last?.path === path ? last.data : undefined, error: e instanceof Error ? e.message : String(e),
          }))
        }
      } while (again && !controller.signal.aborted)
      reading = false
    }
    reload.current = load
    return () => { controller.abort(); reload.current = () => {} }
  }, [path, read])
  useEffect(() => { reload.current() }, [path, version])
  return snapshot?.path === path ? snapshot : undefined
}
