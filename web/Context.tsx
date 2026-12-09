import { roleName } from './api'
import { TokenUsage } from './TokenUsage'
import { useContext } from 'react'
import { Clock, relative, type Session } from './detail'
import { sessionPath, type Transcript } from './transcript'
import { useRead } from './useRead'


export function Usage({ s }: { s?: Session }) {
  const now = useContext(Clock)
  if (!s) return null
  const seconds = Math.max(0, Math.floor(((s.ended_at ? Date.parse(s.ended_at) : now) - Date.parse(s.started_at)) / 1000))
  return <div className="usage">
    <TokenUsage usage={s.usage}/>
    {s.started_at && <span>{seconds < 60 ? seconds + '초' : Math.floor(seconds / 60) + '분'}</span>}</div>
}

function Breakdown({view}: {view: Transcript}) {
  const input = view.context_tokens, window = view.context_window
  if (input === null || !window) return null
  const categories = [
    ['계약', view.head.contract_bytes], ['도구 정의', view.head.tool_bytes], ['첫 입력', view.head.input_bytes],
    ['압축 메모', view.memo_bytes], ['대화 원문', view.tail_bytes],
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
  if (view.compact_limit > 0) rows.push(['자동 압축 여유분', window - view.compact_limit, false])
  rows.push(['남은 공간', Math.max(0, (view.compact_limit || window) - input), false])
  const pct = (tokens: number) => Math.round(100 * tokens / window)
  return <div className="context-summary">
    <div>{input.toLocaleString()} / {window.toLocaleString()} ({pct(input)}%)</div>
    <progress aria-label="컨텍스트 사용량" value={input} max={window}/>
    <ul>{rows.map(([name, tokens, estimate], i) => <li key={name}>
      <i className={'context-color color-' + i}/><span>{name}</span>
      <span>{estimate && '약 '}{tokens.toLocaleString()}</span><span>{pct(tokens)}%</span></li>)}</ul>
  </div>
}

export function Context({ task, s, version }: { task: string; s: Session; version: number }) {
  const read = useRead<Transcript>(sessionPath(task, s) + '/transcript', s.ended_at || version)
  const view = read?.data
  const age = view?.compacted_at && relative(view.compacted_at)
  return <>{read?.error && <div role="alert" className="interp">{read.error}</div>}
    {!read && <div role="status" className="dim">읽는 중…</div>}
    {view && <Breakdown view={view}/>}
    {age && <time className="dim" dateTime={view?.compacted_at}>{age}{age === '방금' ? '' : ' 전'} 압축됨</time>}</>
}

export function SessionPicker({ sessions, selected, choose }: { sessions: Session[]; selected?: Session; choose: (id: number) => void }) {
  return <div className="filters">
    {sessions.toSorted((a, b) => Number(b.role === 'orchestrator') - Number(a.role === 'orchestrator')).map(s => <button className={'fchip' + (selected?.id === s.id ? ' cur' : '')} aria-pressed={selected?.id === s.id}
      key={s.id} onClick={() => choose(s.id)}>{s.role === 'implementer' && s.piece ? s.piece : roleName(s.role) + ' ' + s.id}
      {s.role === 'implementer' && s.piece && sessions.some(other => other.id !== s.id && other.piece === s.piece) && ' · 세션 ' + s.id}</button>)}
</div>
}
