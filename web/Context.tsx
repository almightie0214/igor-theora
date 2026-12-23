import { roleName } from './api'
import { TokenUsage } from './TokenUsage'
import { useContext, useState } from 'react'
import { Modal } from './Modal'
import { ago, Clock, type Session } from './detail'
import { sessionPath, type Transcript } from './transcript'
import { useRead } from './useRead'
import { say } from './text'


export function Usage({ s }: { s?: Session }) {
  const now = useContext(Clock)
  if (!s) return null
  const seconds = Math.max(0, Math.floor(((s.ended_at ? Date.parse(s.ended_at) : now) - Date.parse(s.started_at)) / 1000))
  return <div className="usage">
    <TokenUsage usage={s.usage}/>
    {s.started_at && <span>{seconds < 60 ? say('{seconds}초', {seconds}) : say('{value}분', {value: Math.floor(seconds / 60)})}</span>}</div>
}

function Breakdown({view}: {view: Transcript}) {
  const input = view.context_tokens, window = view.context_window
  if (input === null || !window) return null
  const categories = [
    [say('계약'), view.head.contract_bytes], [say('도구 정의'), view.head.tool_bytes], [say('첫 입력'), view.head.input_bytes],
    [say('압축 메모'), view.memo_bytes], [say('대화 원문'), view.tail_bytes],
  ] as const
  const total = categories.reduce((sum, [, bytes]) => sum + bytes, 0)
  let bytesUsed = 0, allocated = 0
  const rows: [string, number, boolean][] = categories.map(([name, bytes]) => {
    bytesUsed += bytes
    const next = total ? Math.round(input * bytesUsed / total) : 0
    const tokens = next - allocated
    allocated = next
    return [name, tokens, true]
  })
  if (view.compact_limit > 0) rows.push([say('자동 압축 여유분'), window - view.compact_limit, false])
  rows.push([say('남은 공간'), Math.max(0, (view.compact_limit || window) - input), false])
  const pct = (tokens: number) => Math.round(100 * tokens / window)
  return <div className="context-summary">
    <div>{input.toLocaleString()} / {window.toLocaleString()} ({pct(input)}%)</div>
    <progress aria-label={say('컨텍스트 토큰 수')} value={input} max={window}/>
    <ul>{rows.map(([name, tokens, estimate], i) => <li key={name}>
      <i className={'context-color color-' + i}/><span>{name}</span>
      <span>{estimate && say('약') + ' '}{tokens.toLocaleString()}</span><span>{pct(tokens)}%</span></li>)}</ul>
  </div>
}

export function Context({ task, s, version }: { task: string; s: Session; version: number }) {
  const read = useRead<Transcript>(sessionPath(task, s) + '/transcript', s.ended_at || version)
  const view = read?.data
  return <>{read?.error && <div role="alert" className="interp">{read.error}</div>}
    {!read && <div role="status" className="dim">{say('읽는 중…')}</div>}
    {view && <Breakdown view={view}/>}
    {view?.compacted_at && <time className="dim" dateTime={view.compacted_at}>{say('{when} 압축됨', {when: ago(view.compacted_at)})}</time>}</>
}

export function SessionPicker({ sessions, selected, choose }: { sessions: Session[]; selected?: Session; choose: (id: number) => void }) {
  const [open, setOpen] = useState(false)
  if (!selected) return null
  const counts = new Map<string, number>()
  for (const s of sessions) {
    const name = roleName(s.role, s.piece)
    counts.set(name, (counts.get(name) ?? 0) + 1)
  }
  const label = (s: Session) => {
    const name = roleName(s.role, s.piece)
    return counts.get(name)! > 1 ? say('{name} · 세션 {id}', {name, id: s.id}) : name
  }
  if (sessions.length === 1) return <div className="filters">{label(selected)}</div>
  return <div className="filters">
    <button className="fchip" aria-label={say('세션 고르기')} aria-haspopup="dialog" onClick={() => setOpen(true)}>{label(selected)}</button>
    {open && <Modal title={say('세션 고르기')} close={() => setOpen(false)}><div className="session-options">
      {sessions.map(s => <button key={s.id} aria-pressed={selected.id === s.id} onClick={() => {
        setOpen(false)
        choose(s.id)
      }}>{label(s)}</button>)}
    </div></Modal>}
  </div>
}
