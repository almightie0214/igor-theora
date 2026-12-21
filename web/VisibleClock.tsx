import { useEffect, useState, type ReactNode } from 'react'
import { Clock } from './detail'

export function VisibleClock({ active, children }: { active: boolean; children: ReactNode }) {
  const [now, setNow] = useState(Date.now)
  useEffect(() => {
    if (!active) return
    let timer: ReturnType<typeof setInterval> | undefined
    const sync = () => {
      clearInterval(timer)
      if (!document.hidden) {
        setNow(Date.now())
        timer = setInterval(() => setNow(Date.now()), 1000)
      }
    }
    sync()
    document.addEventListener('visibilitychange', sync)
    return () => { document.removeEventListener('visibilitychange', sync); clearInterval(timer) }
  }, [active])
  return <Clock value={now}>{children}</Clock>
}
