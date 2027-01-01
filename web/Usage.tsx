import { useState } from 'react'
import { accountName, roleName, type Account, type AccountProvider, type UsageTotals } from './api'
import { connectionOf } from './connection'
import { csv } from './csv'
import { IconButton } from './icons'
import { useNow } from './Quota'
import { compact } from './detail'
import { downloadText } from './download'
import { dollars, PriceDialog, uncostly, type Price, type Worth } from './Prices'
import { hitRate, reported, usageStatus } from './TokenUsage'
import { UsageDays, dayBefore, dayKey, dayName } from './UsageDays'
import { useRead } from './useRead'
import './settings.css'
import { Loading } from './Loading'
import { say } from './text'

type Row = {key: string; provider?: string; kind?: 'task' | 'conversation'; title?: string; repo?: string; archived?: boolean; usage: UsageTotals; worth?: Worth; /** A model paid by the token, and the price written down for it. */ payable?: boolean; price?: Price}
type Report = {rows: Row[]; total: UsageTotals; /** There once any model has a price. */ worth?: Worth; wrong_prices?: Record<string, string>; archive_errors?: Record<string, string>}

const groupings = {provider: say('프로바이더'), model: say('모델#하나'), account: say('계정#하나'), role: say('역할'), owner: say('대화·Task'), date: say('날짜')} as const
type Grouping = keyof typeof groupings
const periods = [[say('오늘'), 1], [say('7일'), 7], [say('30일'), 30], [say('전체'), 0]] as const
const kinds: Record<string, string> = {no_key: say('키 없음'), key: say('API 키'), service_account: say('서비스 계정')}

function Count({n}: {n: number}) {
  return <span title={n.toLocaleString()}>{compact(n)}</span>
}

function Reported({n, unknown, calls}: {n: number; unknown: number; calls: number}) {
  const r = reported(n, unknown, calls)
  return <td className={unknown ? 'unk' : undefined} title={r.title}>{r.text}</td>
}

/** Cache hits, cache writes and hit rate of a row; calls that did not report them are not counted as 0. */
function Cache({u}: {u: UsageTotals}) {
  return <><Reported n={u.cached_input} unknown={u.cache_unknown} calls={u.calls}/>
    <Reported n={u.cache_write} unknown={u.cache_write_unknown} calls={u.calls}/></>
}

function Rate({u}: {u: UsageTotals}) {
  return <td title={u.cache_unknown && u.cache_percent !== null ? say('캐시 적중을 보고한 {n}건으로 셈', {n: (u.calls - u.cache_unknown).toLocaleString()}) : undefined}>{hitRate(u)}</td>
}

/** Tokens of the chosen project and period, summed under one grouping. */
export function Usage({project, version, providers, accounts}: {project: string; version: number; providers: AccountProvider[]; accounts: Account[]}) {
  const [days, setDays] = useState(7)
  const [by, setBy] = useState<Grouping>('model')
  /** The one day of the period that the table is about. */
  const [picked, setPicked] = useState('')
  const now = useNow()
  const first = days ? dayBefore(now, days - 1) : undefined
  // The day may have left the period while the page stayed open.
  const day = first && picked >= dayKey(first) ? picked : '', start = day ? new Date(day + 'T00:00') : first
  const read = (by: Grouping, since?: Date, until?: Date) => '/api/usage?' + new URLSearchParams({by, ...project && {project}, ...since && {since: since.toISOString()}, ...until && {until: until.toISOString()}})
  const result = useRead<Report>(read(by, start, day ? dayBefore(start!.getTime(), -1) : undefined), version)
  const bars = useRead<Report>(days > 1 ? read('date', first) : '', version)
  const report = result?.data
  /** A provider and how it is reached, or what its account has for a key. */
  function reached(id = '', kind = ''): [string, string] {
    const p = providers.find(p => p.id === id)
    return [p?.name || id, kinds[kind] ?? (p ? connectionOf(p) : '')]
  }
  const today = dayKey(new Date(now))
  function name(r: Row): [string, string] {
    switch (by) {
      case 'provider': return reached(r.key)
      case 'model': return [r.key, reached(r.provider).filter(Boolean).join(' · ')]
      case 'account': {
        const account = accounts.find(a => a.account === r.key && a.provider === r.provider)
        return [account ? accountName(account) : r.key, reached(r.provider, account?.kind).filter(Boolean).join(' · ')]
      }
      case 'role': return [roleName(r.key), '']
      case 'owner': return [r.kind === 'task' ? [r.key, r.title].filter(Boolean).join(' ') : r.title || r.key, [!project && r.repo?.split(/[\\/]/).pop(), r.archived && say('보관됨')].filter(Boolean).join(' · ')]
      case 'date': return [dayName.format(new Date(r.key + 'T00:00')), r.key === today ? say('오늘') : '']
    }
  }
  const total = report?.total, worth = report?.worth, hides = by === 'account' || by === 'owner' ? 'priv' : undefined
  const [pricing, setPricing] = useState<{provider: string; model: string; price?: Price; wrong?: boolean}>()
  // A model has the button that writes its price down even before any has one.
  const priced = !!worth || !!report?.rows.some(r => r.payable)
  const cost = (r: Row) => {
    const text = r.worth && (r.price || r.worth.usd || r.worth.uncounted && !r.worth.unpriced) ? dollars(r.worth.usd) : ''
    if (!r.payable) return text && <span className="priv">{text}</span>
    const open = () => setPricing({provider: r.provider!, model: r.key, price: r.price})
    return r.price ? <button type="button" className="s-text" title={say('단가 고치기')} onClick={open}><span className="priv">{text || dollars(0)}</span></button> :
      <button type="button" className="s-text" onClick={open}>{say('단가 적기')}</button>
  }
  /** The table as it is shown. What no call reported stays empty, since 0 would say that there was none. */
  function save() {
    const figure = (n: number, unknown: number, calls: number) => unknown === calls ? '' : n
    downloadText('theora-usage-' + today + '.csv', csv([[groupings[by], say('구분'), ...worth ? [say('값(달러)')] : [], say('호출'), say('입력'), say('새 입력'), say('캐시 적중'), say('캐시 쓰기'), say('출력')],
      ...report!.rows.map(r => [by === 'date' ? r.key : name(r)[0], name(r)[1], ...worth ? [r.worth?.usd ? Number(r.worth.usd.toFixed(6)) : ''] : [], r.usage.calls, figure(r.usage.input, r.usage.unknown ?? 0, r.usage.calls), r.usage.new_input,
        figure(r.usage.cached_input, r.usage.cache_unknown, r.usage.calls), figure(r.usage.cache_write, r.usage.cache_write_unknown, r.usage.calls), figure(r.usage.output, r.usage.unknown ?? 0, r.usage.calls)])]), 'text/csv')
  }
  return <>
    <section className="s-group"><div className="s-head" data-setting="usage"><h2>{say('쓴 양')}</h2><small>{say('완전히 지운 대화와 Task는 뺌')}</small><div className="s-seg s-end" role="group" aria-label={say('기간')}>
      {periods.map(([label, value]) => <button type="button" key={value} aria-pressed={days === value} onClick={() => {setDays(value); setPicked('')}}>{label}</button>)}</div></div>
    {result?.error && <p className="banner err" role="alert">{result.error}</p>}
    {Object.entries({...bars?.data?.archive_errors, ...report?.archive_errors}).map(([id, why]) =>
      <p className="banner err priv" role="alert" key={id}>{say('보관한 {id}의 사용량을 읽지 못해 일부만 집계했습니다: {why}', {id, why})}</p>)}
    {!!total?.unknown && <p className="s-note">{say('사용량 확인 불가 {unknown}건 · 합계에는 제공자가 보고한 토큰만 포함합니다.', {unknown: total.unknown})}</p>}
    {total && <div className="usage-tiles">
      <div><small>{say('입력 (캐시 포함)')}</small><b><Count n={total.input}/></b></div>
      <div><small>{say('출력')}</small><b><Count n={total.output}/></b></div>
      <div><small>{say('캐시 적중률')}</small><b>{hitRate(total)}</b><span title={reported(total.cached_input, total.cache_unknown, total.calls).title}>{reported(total.cached_input, total.cache_unknown, total.calls).text}</span></div>
      <div><small>{say('새 입력 (캐시 제외)')}</small><b><Count n={total.new_input}/></b></div>
      {worth && <div><small>{say('값#돈')}</small><b className="priv">{dollars(worth.usd)}</b></div>}
    </div>}
    {worth && uncostly(worth) && <p className="s-note">{say('값#돈') + ': ' + uncostly(worth)}</p>}
    {Object.entries(report?.wrong_prices ?? {}).map(([model, why]) => <p className="banner err" role="alert" key={model}>{say('{model}의 단가를 읽을 수 없어 값에서 뺐습니다: {why}', {model, why})}{' '}
      <button type="button" className="s-text" onClick={() => setPricing({provider: model.slice(0, model.indexOf('/')), model: model.slice(model.indexOf('/') + 1), wrong: true})}>{say('단가 고치기')}</button></p>)}
    {bars?.error && <p className="banner err" role="alert">{bars.error}</p>}
    {bars?.data && <UsageDays now={now} days={days} rows={bars.data.rows} day={day} choose={setPicked}/>}
    </section>
    <section className="s-group"><div className="s-head"><h2>{say('나눠 보기')}</h2>
      <div className="s-end"><select className="s-pick" aria-label={say('묶는 기준')} value={by} onChange={e => setBy(e.target.value as Grouping)}>
        {Object.entries(groupings).map(([id, label]) => <option key={id} value={id}>{label}</option>)}</select><IconButton name="dl" data-setting="csv" label={say('CSV로 받기')} disabled={!report?.rows.length} onClick={save}/></div></div>
    {report && total && <div className="usage-scroll" data-setting="price"><table className="usage-table" aria-label={say('{name}별 토큰 분석', {name: groupings[by]})}><thead><tr>
      <th scope="col">{groupings[by]}{day && <small>{dayName.format(start)}</small>}</th>
      {priced && <th scope="col"><abbr title={say('API 키로 쓴 것만, 적은 단가로 셈함')}>{say('값#돈')}</abbr></th>}
      <th scope="col"><abbr title={say('새 입력 + 캐시 적중 + 캐시 쓰기')}>{say('입력')}</abbr></th>
      <th scope="col"><abbr title={say('캐시를 쓰지 않은 입력')}>{say('새 입력')}</abbr></th>
      <th scope="col"><abbr title={say('캐시에서 읽은 입력 (보고하지 않는 호출은 —)')}>{say('캐시 적중')}</abbr></th>
      <th scope="col"><abbr title={say('캐시에 새로 쓴 입력 (보고하지 않는 호출은 —)')}>{say('캐시 쓰기')}</abbr></th>
      <th scope="col">{say('출력')}</th>
      <th scope="col"><abbr title={say('캐시 적중 ÷ 입력')}>{say('적중률')}</abbr></th>
    </tr></thead><tbody>
      <tr className="total"><td>{say('합계')}</td>{priced && <td title={worth && uncostly(worth)}>{worth && <span className="priv">{dollars(worth.usd)}</span>}</td>}<td><Count n={total.input}/></td><td><Count n={total.new_input}/></td>
        <Cache u={total}/><td><Count n={total.output}/></td><Rate u={total}/></tr>
      {report.rows.map(r => {
        const [title, sub] = name(r)
        return <tr key={r.provider + '/' + r.key}><td className="usage-name" title={usageStatus(r.usage)}><b className={hides}>{title}</b>{sub && <small className={by === 'owner' ? hides : undefined}>{sub}</small>}
          <span className="share" title={say('입력 비중')}><i style={{width: (total.input ? r.usage.input / total.input * 100 : 0) + '%'}}/></span></td>
          {priced && <td title={r.worth && uncostly(r.worth)}>{cost(r)}</td>}
          <Reported n={r.usage.input} unknown={r.usage.unknown ?? 0} calls={r.usage.calls}/><td><Count n={r.usage.new_input}/></td>
          <Cache u={r.usage}/><Reported n={r.usage.output} unknown={r.usage.unknown ?? 0} calls={r.usage.calls}/><Rate u={r.usage}/></tr>
      })}
    </tbody></table></div>}
    </section>
    {pricing && <PriceDialog {...pricing} close={() => setPricing(undefined)}/>}
    {!report && !result?.error && <Loading label={say('토큰 분석을 읽는 중…')}/>}
  </>
}
