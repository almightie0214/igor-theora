import { Fragment, useCallback, useEffect, useState } from 'react'
import { request } from './api'
import { rowTime, type Session } from './detail'
import { OutputPath } from './progress'
import { commandResult, filters, matches, sessionPath, type Filter, type ShellCommand, type Transcript } from './transcript'
import { Loading } from './Loading'
import { firstWords, oneLine, withSecrets } from './Secret'
import { useRead } from './useRead'
import { say } from './text'

async function readCommands(path: string, body?: unknown, signal?: AbortSignal) {
  return (await request<Transcript>(path, body, signal)).commands
}

function Output({ c }: { c: ShellCommand }) {
  const reason = c.not_run || c.error
  return <>
    {c.network?.map(line => <div key={line}>{line}</div>)}
    {c.cut && !c.output_tail.length && <div>{say('세션이 끝날 때까지 명령 결과가 기록되지 않았습니다.')}</div>}
    {reason && !c.output_tail.some(line => line.includes(reason)) && <div>{reason}</div>}
    {c.stop_text && <div>{c.stop_text}</div>}
    {c.output_tail.length > 0 && <pre className="tail">{c.output_tail.map((line, i) =>
      <Fragment key={i}>{i > 0 && '\n'}<span className={/^FAIL\b/.test(line) ? 'e' : undefined}>{withSecrets(line)}</span></Fragment>)}</pre>}
    {c.output_files?.map((f, i) => <OutputPath key={i} {...f}/>)}
    {c.truncated && !c.output_files?.length && <div className="dim">{say('잘림 · {output_bytes}B', {output_bytes: c.output_bytes.toLocaleString()})}</div>}</>
}

function SessionRead({task, s, version, receive}: {
  task: string; s: Session; version: number; receive: (id: number, commands?: ShellCommand[]) => void
}) {
  const snap = useRead(sessionPath(task, s) + '/transcript', s.ended_at || version, readCommands)
  const commands = snap?.data
  useEffect(() => { if (commands) receive(s.id, commands) }, [s.id, commands, receive])
  useEffect(() => () => receive(s.id), [s.id, receive])
  const name = s.piece + ' · ' + say('세션 {id}', {id: s.id}) + ' · '
  if (snap?.error) return <div role="status" className="dim">{name + snap.error}</div>
  return commands ? null : <Loading label={name + say('읽는 중…')} lines={[72]}/>
}

function CommandRow({c, piece}: {c: ShellCommand; piece?: string | null}) {
  const [open, setOpen] = useState(false)
  const expandable = c.network?.length || c.output_tail.length > 0 || c.output_files?.length || c.truncated || c.cut || c.not_run || c.error || c.stop_text
  const command = <>{piece && <span className="dim">{piece} · </span>}{oneLine(c.command)}</>
  return <><tr className={open ? 'open' : ''}>
    <td><time dateTime={c.at} title={c.at}>{rowTime(c.at)}</time></td>
    <td className="cmd" title={firstWords(c.command)}>{expandable ? <button className="check-toggle" aria-expanded={open}
      onClick={() => setOpen(!open)}>{command}</button> : command}</td>
    <td className={'command-result ' + (c.stopped ? 'warn' : matches('failed', c) ? 'err' : 'dim')}>{commandResult(c)}</td></tr>
    {open && <tr><td colSpan={3} className="expand"><Output c={c}/></td></tr>}</>
}

export function Commands({ task, sessions, version, piece }: {
  task: string; sessions: Session[]; version: number; piece?: string
}) {
  const [filter, setFilter] = useState<Filter>('all')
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
  rows.sort((a, b) => (Date.parse(b.c.at) || 0) - (Date.parse(a.c.at) || 0))
  const groups = rows.filter(({c}) => matches(filter, c)).map(({s,c}) =>
    <CommandRow key={s.id + ':' + c.id} c={c} piece={piece ? null : s.piece}/>)
  const more = Math.min(5, sessions.length - visible.length)
  return <>{!piece && <div className="filters">{(Object.keys(filters) as Filter[]).map(f => <button className={'fchip' + (f === filter ? ' cur' : '')}
    aria-pressed={f === filter} key={f} onClick={() => setFilter(f)}>
    {filters[f]} <span className="n">{rows.filter(({c}) => matches(f, c)).length}</span></button>)}</div>}{reads}
    {!!rows.length && <table className="command-table"><colgroup><col className="command-time"/><col/><col className="command-status"/></colgroup>
      <thead><tr><th>{say('시각')}</th><th>{say('명령')}</th><th>{say('결과')}</th></tr></thead><tbody>{groups}</tbody></table>}
    {more > 0 && <button className="fchip" onClick={() => setLimit(limit + more)}>{say('이전 세션 {more}개 더 읽기', {more})}</button>}</>
}
