import { useState } from 'react'
import { accountName, roleName, subscriptionName, type Account, type AccountProvider, type UsageTotals } from './api'
import { useNow } from './Quota'
import { compact } from './detail'
import { hitRate, reported, usageStatus } from './TokenUsage'
import { useRead } from './useRead'
import './settings.css'
import { Loading } from './Loading'
import { locale, say } from './text'

type Row = {key: string; provider?: string; kind?: 'task' | 'conversation'; title?: string; repo?: string; usage: UsageTotals}
type Report = {rows: Row[]; total: UsageTotals}

const groupings = {provider: say('프로바이더'), model: say('모델'), account: say('계정'), role: say('역할'), owner: say('대화·Task'), date: say('날짜')} as const
type Grouping = keyof typeof groupings
const periods = [[say('오늘'), 1], [say('7일'), 7], [say('30일'), 30], [say('전체'), 0]] as const
const day = new Intl.DateTimeFormat(locale, {month: 'long', day: 'numeric'})
const kinds: Record<string, string> = {cli:'CLI', no_key: say('키 없음'), key: say('API 키'), service_account: say('서비스 계정')}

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
  const now = useNow()
  const query = new URLSearchParams({by})
  if (project) query.set('project', project)
  if (days) {
    const since = new Date(now)
    since.setHours(0, 0, 0, 0)
    since.setDate(since.getDate() - days + 1)
    query.set('since', since.toISOString())
  }
  const result = useRead<Report>('/api/usage?' + query, version)
  const report = result?.data
  const providerName = (id = '') => providers.find(p => p.id === id)?.name || id
  const today = new Date(now).toLocaleDateString('sv')
  function name(r: Row): [string, string] {
    switch (by) {
      case 'provider': return [providerName(r.key), '']
      case 'model': return [r.key, providerName(r.provider)]
      case 'account': {
        const account = accounts.find(a => a.account === r.key && a.provider === r.provider)
        const kind = account?.kind
        const via = account && kind === 'subscription' ? say('{name} · 직접 연결', {name: subscriptionName(account.provider)}) : [providerName(r.provider), kind && kinds[kind]].filter(Boolean).join(' · ')
        return [account ? accountName(account) : r.key, via]
      }
      case 'role': return [roleName(r.key), '']
      case 'owner': return [r.kind === 'task' ? [r.key, r.title].filter(Boolean).join(' ') : r.title || r.key, project ? '' : (r.repo || '').split(/[\\/]/).pop() || '']
      case 'date': return [day.format(new Date(r.key + 'T00:00')), r.key === today ? say('오늘') : '']
    }
  }
  const total = report?.total
  return <>
    <div className="s-head" data-setting="usage"><div className="s-end">
      <select className="s-quiet" aria-label={say('기간')} value={days} onChange={e => setDays(Number(e.target.value))}>
        {periods.map(([label, value]) => <option key={value} value={value}>{label}</option>)}
      </select></div></div>
    {result?.error && <p className="banner err" role="alert">{result.error}</p>}
    {!!total?.unknown && <p className="s-note">{say('사용량 확인 불가 {unknown}건 · 합계에는 제공자가 보고한 토큰만 포함합니다.', {unknown: total.unknown})}</p>}
    {total && <div className="usage-tiles">
      <div><small>{say('입력 (캐시 포함)')}</small><b><Count n={total.input}/></b></div>
      <div><small>{say('출력')}</small><b><Count n={total.output}/></b></div>
      <div><small>{say('캐시 적중률')}</small><b>{hitRate(total)}</b><span title={reported(total.cached_input, total.cache_unknown, total.calls).title}>{reported(total.cached_input, total.cache_unknown, total.calls).text}</span></div>
      <div><small>{say('새 입력 (캐시 제외)')}</small><b><Count n={total.new_input}/></b></div>
    </div>}
    <div className="s-head"><div className="s-seg" role="group" aria-label={say('묶는 기준')}>{Object.entries(groupings).map(([id, label]) =>
      <button key={id} aria-pressed={by === id} onClick={() => setBy(id as Grouping)}>{label}</button>)}</div></div>
    {report && total && <div className="usage-scroll"><table className="usage-table" aria-label={say('{name}별 토큰 분석', {name: groupings[by]})}><thead><tr>
      <th scope="col">{groupings[by]}</th>
      <th scope="col"><abbr title={say('새 입력 + 캐시 적중 + 캐시 쓰기')}>{say('입력')}</abbr></th>
      <th scope="col"><abbr title={say('캐시를 쓰지 않은 입력')}>{say('새 입력')}</abbr></th>
      <th scope="col"><abbr title={say('캐시에서 읽은 입력 (보고하지 않는 호출은 —)')}>{say('캐시 적중')}</abbr></th>
      <th scope="col"><abbr title={say('캐시에 새로 쓴 입력 (보고하지 않는 호출은 —)')}>{say('캐시 쓰기')}</abbr></th>
      <th scope="col">{say('출력')}</th>
      <th scope="col"><abbr title={say('캐시 적중 ÷ 입력')}>{say('적중률')}</abbr></th>
    </tr></thead><tbody>
      <tr className="total"><td>{say('합계')}</td><td><Count n={total.input}/></td><td><Count n={total.new_input}/></td>
        <Cache u={total}/><td><Count n={total.output}/></td><Rate u={total}/></tr>
      {report.rows.map(r => {
        const [title, sub] = name(r)
        return <tr key={r.provider + '/' + r.key}><td className="usage-name"><b>{title}</b>{sub && <small>{sub}</small>}
          <small>{usageStatus(r.usage)}</small>
          <span className="share" title={say('입력 비중')}><i style={{width: (total.input ? r.usage.input / total.input * 100 : 0) + '%'}}/></span></td>
          <Reported n={r.usage.input} unknown={r.usage.unknown ?? 0} calls={r.usage.calls}/><td><Count n={r.usage.new_input}/></td>
          <Cache u={r.usage}/><Reported n={r.usage.output} unknown={r.usage.unknown ?? 0} calls={r.usage.calls}/><Rate u={r.usage}/></tr>
      })}
    </tbody></table></div>}
    {!report && !result?.error && <Loading label={say('토큰 분석을 읽는 중…')}/>}
  </>
}
