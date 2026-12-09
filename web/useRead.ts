import { useEffect, useRef, useState } from 'react'
import { errorText, request } from './api'

// Keep one read in flight per resource. An event during a read schedules a fresh snapshot.
export function useRead<T>(path: string, version: string | number, read = request<T>, distinguishOpen = false) {
  const [snapshot, setSnapshot] = useState<{ path: string; data?: T; error?: string }>()
  const reload = useRef<() => void>(() => {})
  useEffect(() => {
    if (!path) return
    const controller = new AbortController()
    let reading = false
    let again = false
    let opened = false
    async function load() {
      if (reading) { again = true; return }
      reading = true
      do {
        again = false
        try {
          const url = distinguishOpen && opened ? path + '?refresh=1' : path
          const data = await read(url, undefined, controller.signal)
          opened = true
          if (!controller.signal.aborted) setSnapshot({ path, data })
        } catch (e) {
          if (!controller.signal.aborted) setSnapshot(last => ({
            path, data: last?.path === path ? last.data : undefined, error: errorText(e),
          }))
        }
      } while (again && !controller.signal.aborted)
      reading = false
    }
    reload.current = load
    return () => { controller.abort(); reload.current = () => {} }
  }, [path, read, distinguishOpen])
  useEffect(() => { reload.current() }, [path, version])
  return snapshot?.path === path ? snapshot : undefined
}
