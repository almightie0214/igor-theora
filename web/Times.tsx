import { useEffect, useRef, useState, type ReactNode } from 'react'
import { roleName } from './api'
import { compact, dayLabel, duration, timeOf, type Detail } from './detail'
import { Loading } from './Loading'
import { hideSecrets } from './Secret'
import { say } from './text'
import { useRead } from './useRead'
import './times.css'

interface Span {kind: Kind; act?: string; name?: string; start: string; end: string; failed?: boolean; /** Of a Task. */ session?: number}
interface Spans {spans: Span[]; fill?: {at: string; tokens: number}[]}
type Kind = 'model' | 'command' | 'check' | 'wait'
type Stretch = Span & {from: number; to: number; label: string}

const kinds: [Kind, string][] = [['model', say('모델#하나')], ['command', say('명령')], ['check', say('검사')], ['wait', say('사람을 기다림')]]
const acts: Record<string, string> = {
  work: say('생각과 답'), answer: say('답'), compact: say('컨텍스트 압축'), delegate: say('작업 모델'),
  permission: say('허락 기다림'), question: say('답 기다림'), plan: say('계획 검토 기다림'), word: say('다음 말까지'), start: say('멈춘 뒤 다시 시작까지'),
}
const doing: Record<string, (name: string) => string> = {read: name => say('{name} 읽기', {name}), edit: name => say('{name} 고치기', {name}), search: name => say('{name} 찾기', {name})}

function labelOf(span: Span, detail?: Detail) {
  const name = hideSecrets(span.name ?? '')
  if (span.kind === 'command') return doing[span.act!]?.(name) ?? name
  if (span.kind === 'check') return name + ' · ' + (span.failed ? say('실패') : say('통과'))
  const act = acts[span.act!] ?? '', session = detail?.sessions.find(s => s.id === span.session)
  if (!session) return [act, name].filter(Boolean).join(' · ')
  // A session of a piece can go on in later rounds, so the round is the one the time falls in.
  const round = detail!.rounds.findLast(r => r.started_at <= span.start)?.number
  return [round && say('회차 {n}', {n: round}), roleName(session.role), session.piece, span.act === 'compact' && act].filter(Boolean).join(' · ')
}

/** Stretches that overlap or touch, as one. */
function joined(spans: Stretch[]) {
  const all: {from: number; to: number}[] = []
  for (const {from, to} of spans) {
    const last = all.at(-1)
    if (last && from <= last.to) last.to = Math.max(last.to, to)
    else all.push({from, to})
  }
  return all
}
const length = (parts: {from: number; to: number}[]) => parts.reduce((sum, p) => sum + p.to - p.from, 0)

/** Where a moment stands from left to right, in hundredths. The time in which nothing ran takes no more room than the time in which something did,
 * so that a night between two words does not press the work into a line. */
function axisOf(spans: Stretch[]) {
  const busy = joined(spans.filter(s => s.kind !== 'wait')), start = spans[0].from, end = Math.max(...spans.map(s => s.to))
  const worked = length(busy), idle = end - start - worked, less = worked && idle > worked ? worked / idle : 1
  const knots: [at: number, x: number][] = [[start, 0]]
  const go = (to: number, by: number) => { const [at, x] = knots.at(-1)!; if (to > at) knots.push([to, x + (to - at) * by]) }
  for (const {from, to} of busy) { go(from, less); go(to, 1) }
  go(end, less)
  const whole = knots.at(-1)![1] || 1
  const between = (value: number, of: 0 | 1, to: 0 | 1) => {
    const i = knots.findIndex(k => k[of] >= value)
    if (i < 1) return knots.at(i)![to]
    const [a, b] = [knots[i - 1], knots[i]]
    return a[to] + (b[to] - a[to]) * (value - a[of]) / (b[of] - a[of])
  }
  return {less: less < 1, days: new Date(start).toDateString() !== new Date(end).toDateString(),
    at: (moment: number) => 100 * between(moment, 0, 1) / whole, when: (part: number) => new Date(between(part * whole, 1, 0)).toISOString()}
}

const many = 100
/** How the rows of each were left, as long as this page lives: the panel comes back to where it was scrolled, which may be among rows that were opened. */
const left = new Map<string, {all: boolean; open: boolean}>()
/** Where the time went: a row of bars for each kind of thing that took time, what they come to, and the same in words below. */
export function Times({address, version, detail, fold}: {address: string; version: string | number; detail?: Detail; /** Keeps the words folded, where more stands below. */ fold?: boolean}) {
  const read = useRead<Spans>(address, version), [picked, pick] = useState<{n: number}>(), [{all, open}, setShown] = useState(() => left.get(address) ?? {all: false, open: !fold})
  const show = (more: {all?: boolean; open?: boolean}) => { const now = {all, open, ...more}; left.set(address, now); setShown(now) }
  const rows = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const row = picked && rows.current?.querySelector<HTMLElement>(`[data-n="${picked.n}"]`)
    row?.scrollIntoView({block: 'center', behavior: matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth'})
  }, [picked])
  if (read?.error) return <div role="alert" className="interp">{read.error}</div>
  if (!read?.data) return <Loading/>
  const spans: Stretch[] = read.data.spans.map(s => ({...s, from: Date.parse(s.start), to: Date.parse(s.end), label: labelOf(s, detail)}))
  if (!spans.length) return fold ? null : <div className="empty">{say('아직 걸린 시간이 없습니다')}</div>
  const axis = axisOf(spans), stamp = (at: string) => (axis.days ? dayLabel(at) + ' ' : '') + timeOf(at)
  const lanes = kinds.flatMap(([kind, name]) => {
    const own = spans.flatMap((s, n) => s.kind === kind ? [{...s, n}] : [])
    return own.length ? [{kind, name, own, took: length(joined(own))}] : []
  })
  const names = Object.fromEntries(kinds), hidden = all ? 0 : Math.max(0, spans.length - many)
  const list = <div className="time-rows" ref={rows}>
    {hidden > 0 && <button type="button" className="btn" onClick={() => show({all: true})}>{say('앞선 {n}개 보기', {n: hidden.toLocaleString()})}</button>}
    {spans.slice(hidden).map((s, i) => <div key={hidden + i} data-n={hidden + i} className={picked?.n === hidden + i ? 'on' : undefined}>
      <time dateTime={s.start}>{stamp(s.start)}</time><span className="ell" title={s.label}>{s.label}</span><small>{names[s.kind]} · {short(s.to - s.from)}</small></div>)}</div>
  return <div className="times">
    <div className="lanes">{lanes.map(({kind, name, own}) => <Lane key={kind} name={name} kind={kind}>
      {own.map(s => <button type="button" key={s.n} tabIndex={-1} className={picked?.n === s.n ? 'on' : undefined} aria-label={s.label}
        style={{left: axis.at(s.from) + '%', width: axis.at(s.to) - axis.at(s.from) + '%'}} title={[stamp(s.start), s.label, short(s.to - s.from)].join(' · ')}
        onClick={() => { show({all: true, open: true}); pick({n: s.n}) }}/>)}</Lane>)}
      <div className="scale" aria-hidden="true">{(axis.days ? [0, .5, 1] : [0, .25, .5, .75, 1]).map(part => <span key={part}>{stamp(axis.when(part))}</span>)}</div></div>
    <p>{lanes.map(({name, took}) => name + ' ' + short(took)).join(' · ')}{axis.less && <small>{say('아무것도 돌지 않은 시간은 줄여 그림')}</small>}</p>
    {!!read.data.fill && read.data.fill.length > 1 && <Fill fill={read.data.fill} at={axis.at} stamp={stamp}/>}
    {fold ? <details className="blk" open={open} onToggle={e => e.currentTarget.open !== open && show({open: e.currentTarget.open})}><summary>{say('시간 순서 · {n}개', {n: spans.length.toLocaleString()})}</summary>{open && list}</details> : list}
  </div>
}

const short = (ms: number) => ms < 1000 ? say('{seconds}초', {seconds: '<1'}) : duration(ms)

const Lane = ({name, kind, children}: {name: string; kind: Kind; children: ReactNode}) => <><span>{name}</span><div className={'lane ' + kind}>{children}</div></>

const high = 92
/** What the provider counted that the model took in, answer by answer. It falls where the conversation was compacted or went back. */
function Fill({fill, at, stamp}: {fill: NonNullable<Spans['fill']>; at: (moment: number) => number; stamp: (at: string) => string}) {
  const most = Math.max(...fill.map(f => f.tokens)) * 1.15
  const points = fill.map(f => ({...f, x: at(Date.parse(f.at)), y: high - high * f.tokens / most}))
  return <div className="fill"><h4>{say('컨텍스트')}<small>{compact(fill.at(-1)!.tokens)}</small></h4><div>
    <svg viewBox={'0 0 100 ' + high} preserveAspectRatio="none" aria-hidden="true"><path className="floor" d={`M0 ${high}H100`}/>
      <path d={points.map(({x, y}, i) => (i ? 'L' : 'M') + x + ' ' + y).join('')}/></svg>
    {points.map(({x, y, ...f}, i) => {
      const left = i ? (points[i - 1].x + x) / 2 : 0, right = i < points.length - 1 ? (points[i + 1].x + x) / 2 : 100
      return <i key={i} style={{left: left + '%', width: right - left + '%'}} title={stamp(f.at) + ' · ' + compact(f.tokens)}><b style={{left: right > left ? 100 * (x - left) / (right - left) + '%' : 0, top: y}}/></i>
    })}</div></div>
}
