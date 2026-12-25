import type { PointerEvent } from 'react'
import type { UsageTotals } from './api'
import { compact } from './detail'
import { locale, say } from './text'
import { hideTip, showTip } from './Tips'

export const dayName = new Intl.DateTimeFormat(locale, {month: 'short', day: 'numeric'})
const dateName = new Intl.DateTimeFormat(locale, {day: 'numeric'})
/** The start of a day some days before another one. Days are as this device counts them. */
export function dayBefore(now: number, days: number) {
  const at = new Date(now)
  at.setHours(0, 0, 0, 0)
  at.setDate(at.getDate() - days)
  return at
}
/** A day as the report names it. */
export const dayKey = (at: Date) => at.toLocaleDateString('sv')

/** A bar for each day, as high as its tokens. The chosen one leaves only its day in the table. */
export function UsageDays({now, days, rows, day, choose}: {now: number; days: number; rows: {key: string; usage: UsageTotals}[]; day: string; choose: (day: string) => void}) {
  const bars = Array.from({length: days}, (_, i) => {
    const at = dayBefore(now, days - 1 - i), key = dayKey(at), usage = rows.find(r => r.key === key)?.usage
    // A month of days has no room for a name under each.
    const back = days - 1 - i, named = days === 7 || !i || back % 7 === 0 && i > 4
    return {key, at, named, tokens: usage ? usage.input + usage.output : 0}
  })
  const most = Math.max(...bars.map(b => b.tokens))
  const named = bars.filter(b => b.named)
  const label = (at: Date) => named.findIndex(b => b.at.getMonth() === at.getMonth()) === named.findIndex(b => b.at === at) ? dayName.format(at) : dateName.format(at)
  // Under a finger the tooltip follows it over the bars, and the bar where it lifts is chosen by the tap alone.
  function slide(e: PointerEvent) {
    if (e.pointerType === 'mouse') return
    const bar = document.elementFromPoint(e.clientX, e.clientY)?.closest<HTMLElement>('.usage-bars button')
    if (bar) showTip({at: bar.getBoundingClientRect(), words: bar.getAttribute('aria-label')})
  }
  return <div className="usage-days">
    <div className={day ? 'usage-bars chosen' : 'usage-bars'} role="group" aria-label={say('날짜별 토큰')} onPointerMove={slide} onPointerLeave={hideTip}>
      <small>{compact(most)}</small>
      {bars.map(({key, at, tokens}) => {
        const name = say('{day} · 토큰 {n}', {day: dayName.format(at), n: tokens.toLocaleString()})
        return <button type="button" key={key} aria-label={name} title={name} aria-pressed={day === key} onClick={() => choose(day === key ? '' : key)}>
          <i style={{height: (most ? tokens / most * 100 : 0) + '%'}}/></button>
      })}</div>
    <div className={days === 7 ? 'usage-axis each' : 'usage-axis'} aria-hidden="true">{bars.map(({key, at, named}) => <span key={key}>{named && label(at)}</span>)}</div>
  </div>
}
