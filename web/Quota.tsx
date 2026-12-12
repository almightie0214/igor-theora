import { useEffect, useState } from 'react'
import type { Account } from './api'

export function until(at: string | null, now: number) {
  if (!at) return ''
  const minutes = Math.ceil((Date.parse(at) - now) / 60000)
  if (minutes <= 0) return '지금'
  if (minutes < 60) return minutes + '분'
  const hours = Math.floor(minutes / 60)
  return hours >= 24 ? Math.floor(hours / 24) + '일 ' + hours % 24 + '시간' : hours + '시간 ' + minutes % 60 + '분'
}

export function useNow() {
  const [now, setNow] = useState(Date.now)
  useEffect(() => {const id = setInterval(() => setNow(Date.now()), 60000); return () => clearInterval(id)}, [])
  return now
}

export type QuotaWindow = NonNullable<Account['windows']>[number]

/** One 20px bar per window: kind and what is left inside, the reset time beside it. Short keeps only the time. */
export function QuotaBars({windows, now, short}: {windows: QuotaWindow[]; now: number; short?: boolean}) {
  return <div className="quota-grid">{windows.map((w, i) => {
    const left = w.remaining_percent == null ? null : Math.round(Math.max(0, Math.min(100, w.remaining_percent)))
    const when = until(w.resets_at, now)
    const reset = when && (when === '지금' ? '지금 초기화' : left === 0 ? when + ' 뒤까지 건너뜀' : when + ' 뒤 초기화')
    return [
      <span key={'b' + i} className="qbar" role="img" aria-label={w.label + (left === null ? '' : ' ' + left + '% 남음')}>
        {left !== null && <i className={left <= 20 ? 'low' : ''} style={{width: left + '%'}}/>}
        <span>{w.label}</span>{left !== null && <b>{left}% 남음</b>}
      </span>,
      <time key={'t' + i} dateTime={w.resets_at || undefined} title={reset}>{short ? when : reset}</time>,
    ]
  })}</div>
}
