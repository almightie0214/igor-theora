import { useEffect, useState } from 'react'
import type { Account } from './api'
import { say } from './text'

export function until(at: string | null, now: number) {
  if (!at) return ''
  const minutes = Math.ceil((Date.parse(at) - now) / 60000)
  if (minutes <= 0) return say('지금')
  if (minutes < 60) return say('{minutes}분', {minutes})
  const hours = Math.floor(minutes / 60)
  return hours >= 24 ? say('{days}일 {hours}시간', {days: Math.floor(hours / 24), hours: hours % 24}) : say('{hours}시간 {minutes}분', {hours, minutes: minutes % 60})
}

export function useNow() {
  const [now, setNow] = useState(Date.now)
  useEffect(() => {const id = setInterval(() => setNow(Date.now()), 60000); return () => clearInterval(id)}, [])
  return now
}

export type QuotaWindow = NonNullable<Account['windows']>[number]

/** One 20px bar per window: kind and what is left inside, and beside it how long until it resets, which its title tells in full. */
export function QuotaBars({windows, now, short}: {windows: QuotaWindow[]; now: number; short?: boolean}) {
  return <div className="quota-grid">{windows.map((w, i) => {
    const left = w.remaining_percent == null ? null : Math.round(Math.max(0, Math.min(100, w.remaining_percent)))
    const when = until(w.resets_at, now)
    const reset = when && (Date.parse(w.resets_at!) <= now ? say('지금 초기화') : left === 0 ? say('{when} 뒤까지 건너뜀', {when}) : say('{when} 뒤 초기화', {when}))
    return [
      <span key={'b' + i} className="qbar" role="img" title={w.label} aria-label={left === null ? w.label : w.label + ' ' + say('{left}% 남음', {left})}>
        {left !== null && <i className={left <= 20 ? 'low' : ''} style={{width: left + '%'}}/>}
        <span>{w.label}</span>{left !== null && <b>{say('{left}% 남음', {left})}</b>}
      </span>,
      <time key={'t' + i} dateTime={w.resets_at || undefined} title={reset}>{short || !when || Date.parse(w.resets_at!) <= now ? when : say('{when} 뒤', {when})}</time>,
    ]
  })}</div>
}
