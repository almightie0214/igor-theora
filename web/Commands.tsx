import { Fragment, useCallback, useEffect, useState } from 'react'
import { request } from './api'
import type { Session } from './detail'
import { Icon } from './icons'
import { OutputPath } from './progress'
import { filters, matches, sessionPath, type Filter, type ShellCommand, type Transcript } from './transcript'
import { useRead } from './useRead'

async function readCommands(path: string, body?: unknown, signal?: AbortSignal) {
  return (await request<Transcript>(path, body, signal)).commands
}

function Output({ c }: { c: ShellCommand }) {
  return <>{c.output_tail.length > 0 && <pre className="tail">{c.output_tail.slice(-8).map((line, i) =>
      <Fragment key={i}>{i > 0 && '\n'}<span className={/^FAIL\b/.test(line) ? 'e' : undefined}>{line}</span></Fragment>)}</pre>}
    {c.output_files?.map((f, i) => <OutputPath key={i} {...f}/>)}
    {c.truncated && !c.output_files?.length && <div className="dim">잘림 · {c.output_bytes.toLocaleString()}B</div>}</>
}

function SessionRead({task, s, version, receive}: {
  task: string; s: Session; version: number; receive: (id: number, commands?: ShellCommand[]) => void
}) {
  const snap = useRead(sessionPath(task, s) + '/transcript', s.ended_at || version, readCommands)
  const commands = snap?.data
  useEffect(() => { if (commands) receive(s.id, commands) }, [s.id, commands, receive])
  useEffect(() => () => receive(s.id), [s.id, receive])
  const notice = snap?.error || (!commands ? '읽는 중…' : '')
  return notice ? <div role="status" className="dim">{s.piece} · 세션 {s.id} · {notice}</div> : null
}

function CommandRow({s, c, piece}: {s: Session; c: ShellCommand; piece: boolean}) {
  const ended = Boolean(s.ended_at)
  const failed = matches('실패', c, ended)
  const live = matches('도는 중', c, ended)
  const tone = c.stopped ? 'warn' : failed ? 'err' : live ? 'run' : c.exit_code === 0 ? 'ok' : 'neu'
  const result = c.stopped || (c.exit_code !== null ? (piece || !failed ? '' : 'exit ') + c.exit_code : live ? '도는 중' : '종료 코드 없음')
  if (piece) return <Fragment><tr className={failed ? 'open' : ''}><td className="id">#{c.id}</td>
    <td className="cmd" title={c.command}>{c.command}</td><td><span className={'pill ' + tone}><i className="dot"/>{c.exit_code ?? (c.stopped ? '끊김' : result)}</span></td>
    <td className="stop-reason">{c.stopped}</td></tr>{failed && <tr><td colSpan={4} className="expand"><Output c={c}/></td></tr>}</Fragment>
  return <details className="blk" open={failed}><summary><Icon name="chev" className="chev"/>
    <i className={'dot ' + (live ? 'run pulse' : failed ? tone : 'ring ' + tone)}/>
    <span className="mono">{s.piece} #{c.id}</span><span className="why" title={c.command}>{c.command}</span>
    <span className={'pill cmd-result ' + tone} title={result}><i className="dot"/>{result}</span></summary>
    <div className="blkbody"><Output c={c}/></div></details>
}

export function Commands({ task, sessions, version, piece = false, round }: {
  task: string; sessions: Session[]; version: number; piece?: boolean; round: number
}) {
  const [filter, setFilter] = useState<Filter>('전체')
  const [limit, setLimit] = useState(5)
  const [logs, setLogs] = useState<Record<number, ShellCommand[]>>({})
  const receive = useCallback((id: number, commands?: ShellCommand[]) => setLogs(prev => {
    if (commands) return {...prev, [id]: commands}
    const next = {...prev}
    delete next[id]
    return next
  }), [])
  const visible = piece ? sessions : sessions.slice(0, limit)
  const reads = visible.map(s => <SessionRead key={s.id} {...{task, s, version, receive}}/>)
  const rows = visible.flatMap(s => (logs[s.id] || []).toReversed().map(c => ({s, c})))
  // Stable sorting preserves session and transcript order for calls without a recorded event.
  rows.sort((a, b) => (b.c.event_id || 0) - (a.c.event_id || 0))
  const groups = rows.filter(({s,c}) => matches(filter, c, Boolean(s.ended_at))).map(({s,c}) =>
    <CommandRow key={s.id + ':' + c.id} {...{s, c, piece}}/>)
  const more = Math.min(5, sessions.length - visible.length)
  if (piece) return <>{reads}{!sessions.length ? <div className="dim">구현자 세션 없음</div> :
    <table className="command-table"><colgroup><col className="entry-id"/><col/><col className="c-ex"/><col className="c-num"/></colgroup>
      <thead><tr><th>번호</th><th>명령</th><th>종료</th><th>끊긴 이유</th></tr></thead><tbody>{groups}</tbody></table>}
    {sessions.length > 0 && sessions.every(s => logs[s.id]?.length === 0) && <div className="dim">명령 없음</div>}</>
  return <><div className="filters">{filters.map((f, i) => <button className={'fchip' + (f === filter ? ' cur' : '')}
    aria-pressed={f === filter} key={f} onClick={() => setFilter(f)}>
    {(i === 1 || i === 2) && <i className={'dot ' + (i === 1 ? 'err' : 'run')}/>}
    {f} <span className="n">{rows.filter(({s,c}) => matches(f, c, Boolean(s.ended_at))).length}</span></button>)}
    <span className="dim filter-note">회차 {round} · 최신이 위</span></div>{reads}
    {!sessions.length && <div className="dim">구현자 세션 없음</div>}{groups}
    {more > 0 && <button className="fchip" onClick={() => setLimit(limit + more)}>이전 세션 {more}개 더 읽기</button>}</>
}
