import { useState } from 'react'
import { errorText, request } from './api'
import { SettingsDialog } from './SettingsControls'
import { locale, say } from './text'

/** What a million tokens cost in dollars, as the person wrote it down on a day. */
export interface Price {date: string; input: string; cached_input: string; cache_write: string; output: string}
/** What calls paid by the token cost, and those left out: without a price, or whose tokens the provider did not tell. */
export interface Worth {usd: number; unpriced?: number; uncounted?: number}

export const dollars = (n: number) => n > 0 && n < .01 ? '<$0.01' : '$' + n.toLocaleString(undefined, n >= 100 ? {maximumFractionDigits: 0} : {minimumFractionDigits: 2, maximumFractionDigits: 2})
export const uncostly = ({unpriced, uncounted}: Worth) => [unpriced && say('단가 없는 호출 {n}번 뺌', {n: unpriced.toLocaleString()}), uncounted && say('토큰 수를 모르는 호출 {n}번 뺌', {n: uncounted.toLocaleString()})].filter(Boolean).join(' · ')
export const priceWords = (p: Price) => say('입력 ${input} · 출력 ${output}', {input: p.input, output: p.output})

const rates = {input: say('입력'), cached_input: say('캐시 읽기'), cache_write: say('캐시 쓰기'), output: say('출력')}
type Rate = keyof typeof rates
const plain = (typed: string) => typed.replace(/[$,\s]/g, '')
const right = (typed: string) => /^\d+(\.\d{1,6})?$/.test(plain(typed))

export function PriceDialog({provider, model, price, wrong, close}: {provider: string; model: string; price?: Price; /** What is written down now cannot be read. */ wrong?: boolean; /** saved tells whether the price changed. */ close: (saved: boolean) => void}) {
  const [typed, setTyped] = useState<Record<Rate, string>>({input: '', cached_input: '', cache_write: '', output: '', ...price})
  const [busy, setBusy] = useState(false), [error, setError] = useState('')
  const names = Object.keys(rates) as Rate[], ready = names.every(n => right(typed[n]))
  async function put(price: Record<string, string> | null) {
    setBusy(true)
    try {
      await request('/api/settings/prices', {provider, model, price}, undefined, 'PUT')
      close(true)
    } catch (e) { setError(errorText(e)); setBusy(false) }
  }
  const save = () => put(Object.fromEntries(names.map(n => [n, plain(typed[n])])))
  return <SettingsDialog title={say('{name} 단가', {name: model})} close={() => {if (!busy) close(false)}} footer={<>
    {(price || wrong) && <button type="button" className="s-text danger" disabled={busy} onClick={() => void put(null)}>{say('지우기')}</button>}
    <button type="button" className="s-text" disabled={busy} onClick={() => close(false)}>{say('취소')}</button>
    <button type="button" className="s-text primary" disabled={busy || !ready} onClick={() => void save()}>{say('저장')}</button></>}>
    <p className="s-note">{say('100만 토큰마다 달러로 적습니다. 회사의 값 안내에 있는 수를 그대로 옮기세요.')}</p>
    <div className="rates">{names.map((n, i) => <label className="s-field" key={n}>{rates[n]}<input inputMode="decimal" data-autofocus={i ? undefined : true} value={typed[n]} aria-invalid={!!typed[n] && !right(typed[n])}
      onChange={e => {const value = e.target.value; setTyped(t => ({...t, [n]: value}))}} onKeyDown={e => {if (e.key === 'Enter' && ready && !busy) void save()}}/></label>)}</div>
    {price && <p className="s-note">{say('{day}에 적음', {day: new Date(price.date + 'T00:00').toLocaleDateString(locale, {year: 'numeric', month: 'long', day: 'numeric'})})}</p>}
    {error && <p role="alert">{error}</p>}
  </SettingsDialog>
}
