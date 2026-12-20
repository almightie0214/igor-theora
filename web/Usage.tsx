import { useState } from 'react'
import { accountName, roleName, type Account, type AccountProvider, type UsageTotals } from './api'
import { useNow } from './Quota'
import { compact } from './detail'
import { hitRate, reported } from './TokenUsage'
import { useRead } from './useRead'
import './settings.css'

type Row = {key: string; provider?: string; kind?: 'task' | 'conversation'; title?: string; repo?: string; usage: UsageTotals}
type Report = {rows: Row[]; total: UsageTotals}

const groupings = {provider: '프로바이더', model: '모델', account: '계정', role: '역할', owner: '대화·Task', date: '날짜'} as const
type Grouping = keyof typeof groupings
const periods = [['오늘', 1], ['7일', 7], ['30일', 30], ['전체', 0]] as const
const day = new Intl.DateTimeFormat('ko-KR', {month: 'long', day: 'numeric'})
const kinds: Record<string, string> = {cli:'CLI', no_key: '키 없음', key: 'API 키', service_account: '서비스 계정'}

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
  return <td title={u.cache_unknown && u.cache_percent !== null ? '캐시 적중을 보고한 ' + (u.calls - u.cache_unknown).toLocaleString() + '건으로 셈' : undefined}>{hitRate(u)}</td>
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
        return [account ? accountName(account) : r.key, [providerName(r.provider), kind && kinds[kind]].filter(Boolean).join(' · ')]
      }
      case 'role': return [roleName(r.key), '']
      case 'owner': return [r.kind === 'task' ? [r.key, r.title].filter(Boolean).join(' ') : r.title || r.key, project ? '' : (r.repo || '').split(/[\\/]/).pop() || '']
      case 'date': return [day.format(new Date(r.key + 'T00:00')), r.key === today ? '오늘' : '']
    }
  }
  const total = report?.total
  return <>
    <div className="s-head"><div className="s-end">
      <select className="s-quiet" aria-label="기간" value={days} onChange={e => setDays(Number(e.target.value))}>
        {periods.map(([label, value]) => <option key={value} value={value}>{label}</option>)}
      </select></div></div>
    {result?.error && <p className="banner err" role="alert">{result.error}</p>}
    {!!total?.unknown && <p className="s-note">사용량 확인 불가 {total.unknown}건 · 합계에는 제공자가 보고한 토큰만 포함합니다.</p>}
    {total && <div className="usage-tiles">
      <div><small>입력 (캐시 포함)</small><b><Count n={total.input}/></b></div>
      <div><small>출력</small><b><Count n={total.output}/></b></div>
      <div><small>캐시 적중률</small><b>{hitRate(total)}</b><span title={reported(total.cached_input, total.cache_unknown, total.calls).title}>{reported(total.cached_input, total.cache_unknown, total.calls).text}</span></div>
      <div><small>새 입력 (캐시 제외)</small><b><Count n={total.new_input}/></b></div>
    </div>}
    <div className="s-head"><div className="s-seg" role="group" aria-label="묶는 기준">{Object.entries(groupings).map(([id, label]) =>
      <button key={id} aria-pressed={by === id} onClick={() => setBy(id as Grouping)}>{label}</button>)}</div></div>
    {report && total && <div className="usage-scroll"><table className="usage-table" aria-label={groupings[by] + '별 토큰 분석'}><thead><tr>
      <th scope="col">{groupings[by]}</th>
      <th scope="col"><abbr title="새 입력 + 캐시 적중 + 캐시 쓰기">입력</abbr></th>
      <th scope="col"><abbr title="캐시를 쓰지 않은 입력">새 입력</abbr></th>
      <th scope="col"><abbr title="캐시에서 읽은 입력 (보고하지 않는 호출은 —)">캐시 적중</abbr></th>
      <th scope="col"><abbr title="캐시에 새로 쓴 입력 (보고하지 않는 호출은 —)">캐시 쓰기</abbr></th>
      <th scope="col">출력</th>
      <th scope="col"><abbr title="캐시 적중 ÷ 입력">적중률</abbr></th>
    </tr></thead><tbody>
      <tr className="total"><td>합계</td><td><Count n={total.input}/></td><td><Count n={total.new_input}/></td>
        <Cache u={total}/><td><Count n={total.output}/></td><Rate u={total}/></tr>
      {report.rows.map(r => {
        const [title, sub] = name(r)
        return <tr key={r.provider + '/' + r.key}><td className="usage-name"><b>{title}</b>{sub && <small>{sub}</small>}
          <small>{r.usage.cli ? (r.usage.cli < r.usage.calls ? 'API + CLI' : 'CLI') + ' · 에이전트 자체 격리' : 'API'}{r.usage.subscriptions ? ' · 구독 한도' : ''} · {r.usage.unknown ? `확인 불가 ${r.usage.unknown}건` : '보고됨'}</small>
          <span className="share" title="입력 비중"><i style={{width: (total.input ? r.usage.input / total.input * 100 : 0) + '%'}}/></span></td>
          <Reported n={r.usage.input} unknown={r.usage.unknown ?? 0} calls={r.usage.calls}/><td><Count n={r.usage.new_input}/></td>
          <Cache u={r.usage}/><Reported n={r.usage.output} unknown={r.usage.unknown ?? 0} calls={r.usage.calls}/><Rate u={r.usage}/></tr>
      })}
    </tbody></table></div>}
    {!report && !result?.error && <p role="status">토큰 분석을 읽는 중…</p>}
  </>
}
