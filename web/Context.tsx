import { Fragment, useContext, useState } from 'react'
import { byteSize, Clock, timeOf, type Session } from './detail'
import { Icon } from './icons'
import { sessionPath, type Segment, type Transcript } from './transcript'
import { useRead } from './useRead'

const compact = new Intl.NumberFormat('en', { notation: 'compact', maximumFractionDigits: 1 })
const tokens = (n: number) => compact.format(n).replace('K', 'k')

export function Usage({ s }: { s?: Session }) {
  const now = useContext(Clock)
  if (!s) return null
  const seconds = Math.max(0, Math.floor(((s.ended_at ? Date.parse(s.ended_at) : now) - Date.parse(s.started_at)) / 1000))
  const percent = s.context_usage === null ? null : Math.round(s.context_usage * 100)
  return <div className="usage">
    {s.context_tokens !== null && <span>맥락 <b>{tokens(s.context_tokens)}</b>{s.context_window !== null && ' / ' + tokens(s.context_window)}</span>}
    {percent !== null && <><span className="bar"><i style={{width: Math.min(percent, 100) + '%'}}/></span><span>한도의 {percent}%</span></>}
    {s.tokens !== null && <span>누적 {tokens(s.tokens)}</span>}
    {s.cache_percent !== null && <span>캐시 {Math.round(s.cache_percent)}%</span>}
    {s.started_at && <span>{seconds < 60 ? seconds + '초' : Math.floor(seconds / 60) + '분'}</span>}</div>
}

type RawItem = { id: number; source: string; bytes?: number; item: unknown; truncated: boolean }
function Original({ path, head = false }: { path: string; head?: boolean }) {
  const read = useRead<RawItem | RawItem[]>(path, 0)
  const raw = read?.data
  return <>{read?.error && <div role="alert" className="interp">{read.error}</div>}
    {!read && <div role="status" className="dim">읽는 중…</div>}
    {raw && (Array.isArray(raw) ? raw : [raw]).map(row => <div key={row.id}>
      {head && <div className="kv">#{row.id} · {headNames[row.source] || row.source} · {byteSize(row.bytes ?? 0)}</div>}
      <pre className="tail">{typeof row.item === 'string' ? row.item : JSON.stringify(row.item, null, 2)}</pre>
      {row.truncated && <div className="dim">256KB에서 자름</div>}</div>)}</>
}

const headNames: Record<string, string> = {instructions: '계약', tool: '도구', head: '첫 입력'}
const memoNames: Record<string, string> = {plan: '계획', discarded: '버린 접근', hypothesis: '가설', next: '다음', keep: '원문으로 남긴 번호'}
const ids = (values: number[] | null | undefined) => values?.map(v => '#' + v).join(', ') || '없음'

function Compression({ segment: v, index }: { segment: Segment; index: number }) {
  const memo = v.memo
  return <details className="blk" open={index === 0}><summary><Icon name="chev" className="chev"/>
    <i className="dot info"/><b>압축 구간 {index + 1}</b><span className="dim clip">#{v.first_id}–#{v.last_id}
      {v.recorded_at && ' · ' + timeOf(v.recorded_at)}{v.memo_error && ' · ' + v.memo_error}</span></summary>
    <div className="blkbody"><div className="sect">작업 기록 <span className="dim">하네스가 만듦</span></div>
      <div className="kv">바꾼 파일 <span className="mono">{v.changed_files.join(', ') || '없음'}</span> · 읽은 파일 {v.read_files}</div>
      <div className="kv">명령 {v.commands} · 실패 {v.failed} · 끊김 {v.stopped}</div><div className="sect">모델 메모</div>
      {v.memo_error && <div className="interp">{v.memo_error}</div>}
      {memo && <dl className="memo"><dt>계획</dt><dd>{memo.plan}</dd><dt>버린 접근</dt><dd>{memo.discarded.join('\n')}</dd>
        <dt>가설</dt><dd>{memo.hypothesis}</dd><dt>다음</dt><dd>{memo.next}</dd></dl>}
      <div className="kv">원문으로 남긴 번호 {ids(memo?.keep)} · 버린 번호 {ids(v.dropped_ids)}</div>
      <div className="kv">빈 칸 {v.empty_fields?.map(f => memoNames[f] || f).join(', ') || '없음'}</div></div></details>
}

export function Context({ task, s, version }: { task: string; s: Session; version: number }) {
  const path = sessionPath(task, s)
  const read = useRead<Transcript>(path + '/transcript', s.ended_at || version)
  const [headOpen, setHeadOpen] = useState(false)
  const [entry, setEntry] = useState<number>()
  const view = read?.data
  return <>{read?.error && <div role="alert" className="interp">{read.error}</div>}
    {!read && <div role="status" className="dim">읽는 중…</div>}
    {view && <><details className="blk" open={headOpen} onToggle={e => setHeadOpen(e.currentTarget.open)}>
      <summary><Icon name="chev" className="chev"/><i className="dot ring neu"/><b>고정 머리</b>
        <span className="dim head-sizes">계약 {byteSize(view.head.contract_bytes)} · 도구 {view.head.tool_count}개 {byteSize(view.head.tool_bytes)} · 첫 입력 {byteSize(view.head.input_bytes)}</span></summary>
      {headOpen && <div className="blkbody"><Original path={path + '/head'} head/></div>}</details>
      {view.segments.map((v, i) => <Compression key={v.first_id + '-' + v.last_id} segment={v} index={i}/>)}
      <div className="sect">원문 꼬리 <span className="dim">{view.tail.length ? '#' + view.tail[0].id + '–#' + view.tail.at(-1)!.id : '없음'}</span></div>
      <table><colgroup><col className="entry-id"/><col/></colgroup><tbody>{view.tail.map(row => <Fragment key={row.id}>
        <tr className="hov" onClick={() => setEntry(entry === row.id ? undefined : row.id)}><td className="id">#{row.id}</td>
          <td className="cmd"><button className="check-toggle" aria-expanded={entry === row.id} title={row.kind + ' · ' + row.summary}>
            {row.kind} · {row.summary}</button></td></tr>
        {entry === row.id && <tr><td colSpan={2} className="expand"><Original path={path + '/entries/' + row.id}/></td></tr>}</Fragment>)}</tbody></table></>}
  </>
}

export function SessionPicker({ sessions, selected, choose }: { sessions: Session[]; selected?: Session; choose: (id: number) => void }) {
  return <div className="filters"><span className="dim session-label">세션</span>
    {sessions.toSorted((a, b) => Number(b.role === 'orchestrator') - Number(a.role === 'orchestrator')).map(s => <button className={'fchip' + (selected?.id === s.id ? ' cur' : '')} aria-pressed={selected?.id === s.id}
      key={s.id} onClick={() => choose(s.id)}>{s.role === 'orchestrator' ? '조율자 ' + s.id : s.piece}
      {s.piece && sessions.some(other => other.id !== s.id && other.piece === s.piece) && ' · 세션 ' + s.id}</button>)}
    <span className="dim filter-note">읽기 전용</span></div>
}
