import { Fragment, useEffect, useState } from 'react'
import { conversationPath, roleName, taskPath, type UsageTotals } from './api'
import { IconButton } from './icons'
import { useRead } from './useRead'
import { hasTokens, TokenUsage } from './TokenUsage'
import './settings.css'

type Detail = {usage: UsageTotals; role: string; provider: string; model: string; account: string}
type Row = {usage: UsageTotals; kind: 'task' | 'conversation'; id: string; title: string; repo: string; last_at: string; details: Detail[]}
type Report = {rows: Row[]; total: UsageTotals}
const date = new Intl.DateTimeFormat('ko-KR',{month:'short',day:'numeric',hour:'2-digit',minute:'2-digit',hourCycle:'h23'})

function UsageRows({report,project,navigate}: {report: Report; project: string; navigate: (path: string) => void}) {
  const [expanded,setExpanded] = useState('')
  const rows = report.rows.filter(row => hasTokens(row.usage))
  return <>
    <TokenUsage usage={report.total} showHits/>
    {!!rows.length &&
      <table className="usage-table" aria-label="Task·대화별 토큰"><thead><tr>
        <th scope="col" aria-label="이름"/>{!project && <th scope="col" aria-label="프로젝트"/>}
        <th scope="col" aria-label="새 입력 · 출력 · 캐시 적중 입력 · 적중률"/><th scope="col" aria-label="마지막"/>
      </tr></thead><tbody>{rows.map(r => {
        const key = r.kind+'-'+r.id
        const open = expanded === key
        const path = r.kind === 'task' ? taskPath(r.id) : conversationPath(r.id)
        const title = r.kind === 'task' ? [r.id,r.title].filter(Boolean).join(' ') : r.title || r.id
        return <Fragment key={key}><tr className="usage-row">
          <td className="usage-name"><div><IconButton label={title+' 세부 사용량 '+(open ? '접기' : '펼치기')} name={open ? 'down' : 'chev'}
            aria-expanded={open} onClick={() => setExpanded(open ? '' : key)}/>
            <a href={path} title={title} onClick={e => {
              if (!e.ctrlKey && !e.metaKey && !e.shiftKey && !e.altKey) { e.preventDefault(); navigate(path) }
            }}>{title}</a></div></td>
          {!project && <td className="usage-project" title={r.repo}>{r.repo.split(/[\\/]/).pop()}</td>}
          <td><TokenUsage usage={r.usage} showHits/></td>
          <td className="usage-time"><time dateTime={r.last_at} title={r.last_at}>{date.format(new Date(r.last_at))}</time></td>
        </tr>{open && <tr className="usage-detail"><td colSpan={project ? 3 : 4}>
          <ul aria-label={title+' 세부 사용량'}>{r.details.filter(d => hasTokens(d.usage)).map(d => <li key={JSON.stringify([d.role,d.provider,d.model,d.account])}>
            <span>{[roleName(d.role),d.provider,d.model,d.account].filter(Boolean).join(' · ')}</span>
            <TokenUsage usage={d.usage} showHits/>
          </li>)}</ul>
        </td></tr>}</Fragment>
      })}</tbody></table>}
  </>
}

export function Usage({project, version, navigate}: {
  project: string; version: number; navigate: (path: string) => void
}) {
  const [days,setDays] = useState(7)
  const [now,setNow] = useState(Date.now)
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()),60000)
    return () => clearInterval(timer)
  },[])
  const query = new URLSearchParams()
  if (project) query.set('project',project)
  if (days) {
    const since = new Date(now)
    since.setHours(0,0,0,0)
    since.setDate(since.getDate()-days+1)
    query.set('since',since.toISOString())
  }
  const result = useRead<Report>('/api/usage?'+query,version)
  return <div className="col settings-page usage-page">
    <section aria-labelledby="tokens-heading"><div className="settings-heading"><h2 id="tokens-heading">토큰</h2>
      <select className="settings-end" aria-label="사용량 기간" value={days} onChange={e => setDays(Number(e.target.value))}>
        <option value={1}>오늘</option><option value={7}>7일</option><option value={30}>30일</option><option value={0}>전체</option>
      </select></div>
      {result?.error && <p className="banner err" role="alert">{result.error}</p>}
      {result?.data ? <UsageRows report={result.data} project={project} navigate={navigate}/> :
        !result?.error && <p role="status">사용량을 읽는 중…</p>}
    </section>
  </div>
}
