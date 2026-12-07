import { Fragment, useEffect, useRef, useState } from 'react'
import { AlertDialog } from '@astryxdesign/core/AlertDialog'
import { conversationPath, request, taskPath, type Account } from './api'
import { IconButton } from './icons'
import { useRead } from './useRead'
import './settings.css'

type Totals = {input: number; cached_input: number | null; output: number}
type Detail = Totals & {role: string; provider: string; model: string; account: string}
type Row = Totals & {kind: 'task' | 'conversation'; id: string; title: string; repo: string; last_at: string; details: Detail[]}
type Report = {rows: Row[]; total: Totals}
const compact = new Intl.NumberFormat('en', {notation:'compact', maximumFractionDigits:1})
const number = (n: number) => compact.format(n).toLowerCase()
const cache = (t: Totals) => t.cached_input === null ? '' : (t.input ? Math.round(100*t.cached_input/t.input) : 0)+'%'
const date = new Intl.DateTimeFormat('ko-KR',{month:'short',day:'numeric',hour:'2-digit',minute:'2-digit',hourCycle:'h23'})
const message = (e: unknown) => e instanceof Error ? e.message : String(e)

function resetTime(at: string | null, now: number) {
  if (!at) return ''
  const minutes = Math.ceil((Date.parse(at)-now)/60000)
  if (minutes <= 0) return '재설정 시각 지남'
  if (minutes < 60) return minutes+'분 후 재설정'
  const hours = Math.floor(minutes/60)
  return hours >= 24 ? Math.floor(hours/24)+'일 '+hours%24+'시간 후 재설정' : hours+'시간 '+minutes%60+'분 후 재설정'
}

function Accounts({accounts, refresh, now}: {accounts?: Account[]; refresh: () => void; now: number}) {
  const [remove,setRemove] = useState<Account>()
  // Keep the text while the dialog animates closed.
  const shown = useRef<Account>(undefined)
  if (remove) shown.current = remove
  const target = shown.current
  const [busy,setBusy] = useState('')
  const [error,setError] = useState('')
  const [failures,setFailures] = useState<Record<string,string>>({})
  async function refreshQuota() {
    setBusy('refresh')
    setError('')
    try {
      const result = await request<{errors: Record<string,string>}>('/api/accounts/refresh',{})
      setFailures(result.errors)
    } catch (e) {
      setError(message(e))
    } finally {
      setBusy('')
      refresh()
    }
  }
  async function logout() {
    if (!remove) return
    setBusy('logout')
    setError('')
    try {
      await request('/api/accounts/'+encodeURIComponent(remove.account),undefined,undefined,'DELETE')
    } catch (e) {
      setError(message(e))
    } finally {
      refresh()
      setBusy('')
      setRemove(undefined)
    }
  }
  return <section aria-labelledby="accounts-heading">
    <div className="settings-heading"><h2 id="accounts-heading">계정</h2><div className="settings-end">
      {busy === 'refresh' && <span role="status">조회 중…</span>}
      <IconButton name="refresh" label="한도·잔액 다시 조회" disabled={!!busy} onClick={refreshQuota}/>
    </div></div>
    {error && <p className="banner err" role="alert">{error}</p>}
    {!accounts && <p role="status">계정을 읽는 중…</p>}
    {accounts?.length === 0 && <p className="settings-note"><code>theora login &lt;provider&gt;</code>로 로그인하세요.</p>}
    {accounts?.map(a => {
      const command = 'theora login '+a.provider
      const status = a.state?.rejected_status
      return <div className="account-row" key={a.account || a.provider}>
        <div className="account-identity"><strong>{a.account || a.provider}</strong>
          {a.logged_in && <small>{[a.provider === a.account ? '' : a.provider,a.email].filter(Boolean).join(' · ')}</small>}</div>
        <div className="account-info">
          {!a.logged_in ? <span className="account-state"><i className="dot warn"/>로그인 없음 · <code>{command}</code></span> : <>
            <div className="account-billing">{a.plan && <b>{a.plan}</b>}{a.credits && <span>잔액 <b>{a.credits}</b></span>}
              {(a.credit_state === 'usable' || a.credit_state === 'none') && <span>{a.credit_state === 'usable' ? '추가 사용 가능' : '추가 사용 불가'}</span>}</div>
            {!!status && <span className="account-state"><i className="dot err"/>거부됨 {status} · 다시 로그인 필요 · <code>{command}</code></span>}
            {a.windows?.map(w => <div className="quota-window" key={w.label}><span>{w.label}</span>
              <span className="quota-track" aria-hidden="true">{w.remaining_percent !== null && <i className={w.severity || ''}
                style={{width:Math.max(0,Math.min(100,w.remaining_percent))+'%'}}/>}</span>
              <b>{w.remaining_percent !== null && Math.round(w.remaining_percent)+'% 남음'}</b>
              <time dateTime={w.resets_at || undefined} title={w.resets_at || undefined}>{resetTime(w.resets_at,now)}</time>
            </div>)}
            {failures[a.account] && <p className="banner err" role="alert">{failures[a.account]}</p>}
          </>}
        </div>
        {a.logged_in ? <IconButton name="logout" label={a.account+' 로그아웃'} disabled={!!busy} onClick={() => setRemove(a)}/> :
          <IconButton name="copy" label={command+' 명령 복사'} onClick={async () => {
            try { await navigator.clipboard.writeText(command) } catch { setError('로그인 명령을 복사할 수 없습니다.') }
          }}/>}
      </div>
    })}
    <AlertDialog className="stop-dialog" width={420} isOpen={!!remove} onOpenChange={open => { if (!open && !busy) setRemove(undefined) }}
      title={target ? target.account+' 계정을 로그아웃할까요?' : ''} description={target ? '이 계정의 인증 파일과 저장된 한도·잔액을 지웁니다. 다시 쓰려면 theora login '+target.provider+'를 실행하세요.' : ''}
      cancelLabel="취소" actionLabel="로그아웃" isActionLoading={busy === 'logout'} onAction={logout}/>
  </section>
}

function UsageRows({report,project,navigate}: {report: Report; project: string; navigate: (path: string) => void}) {
  const [expanded,setExpanded] = useState('')
  return <>
    <p className="token-total">입력 <b>{number(report.total.input)}</b>{cache(report.total) && <> · 캐시 적중 <b>{cache(report.total)}</b></>} · 출력 <b>{number(report.total.output)}</b></p>
    {!!report.rows.length &&
      <table className="usage-table" aria-label="Task·대화별 토큰"><thead><tr>
        <th scope="col" aria-label="이름"/>{!project && <th scope="col" aria-label="프로젝트"/>}
        {['입력','캐시 %','출력'].map(l => <th scope="col" key={l}>{l}</th>)}<th scope="col" aria-label="마지막"/>
      </tr></thead><tbody>{report.rows.map(r => {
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
          <td data-label="입력">{number(r.input)}</td><td data-label="캐시">{cache(r)}</td><td data-label="출력">{number(r.output)}</td>
          <td className="usage-time"><time dateTime={r.last_at} title={r.last_at}>{date.format(new Date(r.last_at))}</time></td>
        </tr>{open && <tr className="usage-detail"><td colSpan={project ? 5 : 6}>
          <ul aria-label={title+' 세부 사용량'}>{r.details.map(d => <li key={JSON.stringify([d.role,d.provider,d.model,d.account])}>
            <span>{[d.role,d.provider,d.model,d.account].filter(Boolean).join(' · ')}</span>
            <small>입력 {number(d.input)} · 캐시 {cache(d)} · 출력 {number(d.output)}</small>
          </li>)}</ul>
        </td></tr>}</Fragment>
      })}</tbody></table>}
  </>
}

export function Usage({accounts, accountError, project, version, refresh, navigate}: {
  accounts?: Account[]; accountError?: string; project: string; version: number; refresh: () => void; navigate: (path: string) => void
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
    {accountError && <p className="banner err" role="alert">{accountError}</p>}
    <Accounts accounts={accounts} refresh={refresh} now={now}/>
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
