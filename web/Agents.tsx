import { JobControls, type Job } from './Sandbox'
import { Fragment, useState, type KeyboardEvent, type ReactNode } from 'react'
import { conversationEndpoint, endReason, exceptionText, isRunning, isStopped, nothingToChange, panelPath, roleName, taskPath, type Task } from './api'
import { leaveOf, leaves, type View } from './conversation'
import { Elapsed, pieceName, timeOf } from './detail'
import { Icon } from './icons'
import { useTextScale } from './look'
import { ErrorBand } from './Panel'
import { VisibleClock } from './VisibleClock'
import { useRead } from './useRead'
import './agents.css'
import { say } from './text'

interface RoleModel { role: string; provider: string; model: string; calls: number; last_at: string; call: number | null }
interface AgentSession { role: string; piece: string | null; ended_at: string | null; model: string }
interface AgentTask extends Task { sessions: AgentSession[]; pieces: {id: string; status: string; reviews: number}[] }
/** GET /api/conversations/{id}/agents */
export interface Agents { run: string; roles: RoleModel[]; tasks: AgentTask[]; background: Job[] }

type State = 'run' | 'done' | 'fail' | ''
interface Node {
  key: string; mark: string; name: string; sub: ReactNode; state: State; word: string
  job?: Job; go?: () => void; hint?: string; /** Opens what it and the orchestrator said to each other. */ said?: () => void; kids: Node[]; fold?: boolean // fold: a Task, its sessions behind +/−
}

const mark = (model: string) => (model[0] || '?').toUpperCase()
const words: Record<State, string> = {run: say('도는 중'), done: say('끝남'), fail: say('멈춤#상태'), '': ''}
const roleNames: Record<string, string> = {reader: say('읽는 모델')}
const readerOrder = ['reader', 'judge', 'design-review', 'review']

/** The conversation's agents as a tree: background commands, reading models, then Tasks with their sessions. */
function tree(view: View, data: Agents, open: (id: string) => boolean, chat: (call?: number) => void, go: (path: string) => void): Node {
  const assistant = data.roles.find(r => r.role === 'assistant')?.model || view.model.model
  const busy = ['working', 'preparing', 'asking', 'rewinding'].includes(view.status)
  const node = (n: Partial<Node> & Pick<Node, 'key' | 'name' | 'sub'>): Node =>
    ({mark: '?', state: '', word: words[n.state || ''], kids: [], ...n})
  const jobs = data.background.map(j => {
    const state: State = !j.ended_at ? 'run' : j.exit_code || j.stopped ? 'fail' : 'done'
    return node({key: 'bg' + j.n, job: j, mark: '>_', name: j.command, sub: <Elapsed start={j.started_at} end={j.ended_at ?? null}/>, state,
      word: state === 'fail' && !j.stopped ? 'exit ' + j.exit_code : words[state],
      go: () => go(panelPath(view.id, 'terminal', {job: j.n, run: data.run})), hint: say('누르면 출력 보기 (터미널)')})
  })
  const readers = readerOrder.flatMap(role => data.roles.filter(r => r.role === role)).map(r => node({key: 'role-' + r.role, mark: mark(r.model),
    name: roleNames[r.role] ?? roleName(r.role), sub: r.model + ' · ' + timeOf(r.last_at), word: say('{calls}회', {calls: r.calls}),
    go: r.call ? () => chat(r.call!) : undefined, hint: say('누르면 그 도구 호출로')}))
  const tasks = data.tasks.map(t => {
    const live = isRunning(t), path = taskPath(t.id, view.id)
    // A session or piece left open by a Task that no longer runs was cut off.
    const session = (s?: AgentSession): State => !s ? '' : s.ended_at ? 'done' : live ? 'run' : 'fail'
    const piecePath = (id: string) => path + '/piece/' + encodeURIComponent(id)
    const last = (role: string, piece: string | null) => t.sessions.findLast(s => s.role === role && s.piece === piece)
    const orchestrators = t.sessions.filter(s => s.role === 'orchestrator'), orchestrator = orchestrators.at(-1)
    const pieces = t.pieces.map(p => {
      const implementer = last('implementer', p.id)
      const state: State = p.status === 'running' || p.status === 'asking' ? (live ? 'run' : 'fail') : p.status === 'done' ? 'done' : p.status === 'stopped' ? '' : 'fail'
      return node({key: t.id + '/' + p.id, mark: mark(implementer?.model || ''), name: pieceName(p.id), sub: [implementer?.model, p.reviews > 0 && say('리뷰 {reviews}', {reviews: p.reviews})].filter(Boolean).join(' · '),
        state, go: () => go(piecePath(p.id)), hint: say('누르면 대화 보기'), said: () => go(path + '/record?said=' + encodeURIComponent(p.id))})
    })
    const reviewer = last('reviewer', null)
    const state: State = live ? 'run' : t.end_reason === 'passed' ? 'done' : isStopped(t) ? 'fail' : ''
    return node({key: t.id, mark: 'T', name: t.id + ' ' + t.title, fold: true,
      sub: [exceptionText(t.exceptions), t.ended_at && (t.unchanged ? nothingToChange : endReason(t.end_reason)), t.round > 0 && say('회차 {n}', {n: t.round})].filter(Boolean).join(' · ') || say('기다림'), state,
      go: () => go(path), hint: say('누르면 Task 보기'),
      kids: !orchestrator || !open(t.id) ? [] : [node({key: t.id + '/o', mark: mark(orchestrator.model), name: roleName('orchestrator'),
        sub: [orchestrator.model, say('세션 {n}', {n: orchestrators.length})].filter(Boolean).join(' · '), state: session(orchestrator), go: () => go(piecePath('orchestrator')), hint: say('누르면 대화 보기'),
        kids: [...pieces, ...reviewer ? [node({key: t.id + '/reviewer', mark: mark(reviewer.model), name: roleName('reviewer'), sub: reviewer.model,
          state: session(reviewer), go: () => go(piecePath('reviewer')), hint: say('누르면 대화 보기'), said: () => go(path + '/record?said=reviewer')})] : []]})],
    })
  })
  return node({key: 'root', mark: mark(assistant), name: say('대화 도우미'), sub: assistant + ' · ' + leaves[leaveOf(view)],
    state: busy ? 'run' : view.status === 'error' ? 'fail' : '',
    word: view.sandbox_pending ? say('샌드박스 준비 중') : {working: say('작업 중'), preparing: say('준비 중'), asking: say('묻는 중'), error: say('오류')}[view.status] || '',
    go: () => chat(), hint: say('누르면 대화 맨 아래로'), kids: [...jobs, ...readers, ...tasks]})
}

/** §7 agent graph: a simple tree, one column per depth with siblings stacked, SVG elbows under HTML cards. */
export function AgentGraph({view, data, compact, chat, go}: {view: View; data: Agents; compact: boolean; chat: (call?: number) => void; go: (path: string) => void}) {
  const [folds, setFolds] = useState<Record<string, boolean>>({})
  // An ended Task starts folded.
  const open = (id: string) => folds[id] ?? data.tasks.some(t => t.id === id && isRunning(t))
  const root = tree(view, data, open, chat, go)
  // A card is as large as the letters in it need.
  const scale = useTextScale(), W = Math.round(scale * (data.background.length ? (compact ? 150 : 206) : (compact ? 184 : 216))), H = Math.round(scale * 52), GX = compact ? 28 : 36, GY = 10, PAD = 12, R = 6
  type Placed = {n: Node; d: number; row: number; end: number}
  const placed: Placed[] = [], edges: [Placed, Placed][] = []
  const lay = (n: Node, d: number, row: number): Placed => {
    const end = row + (n.job && (!n.job.ended_at || n.job.problem) ? 2 : 1)
    const me: Placed = {n, d, row, end}
    placed.push(me)
    let r = row
    for (const k of n.kids) { const c = lay(k, d + 1, r); edges.push([me, c]); r = c.end }
    me.end = Math.max(r, end)
    return me
  }
  const top = lay(root, 0, 0)
  const X = (m: Placed) => PAD + m.d * (W + GX), Y = (m: Placed) => PAD + m.row * (H + GY)
  const w = PAD * 2 + (Math.max(...placed.map(m => m.d)) + 1) * (W + GX) - GX
  const h = PAD * 2 + top.end * (H + GY) - GY
  const rank = {done: 0, fail: 1, '': 1, run: 2}
  return <VisibleClock active={data.background.some(j => !j.ended_at)}><div className="graph" style={{width: w, height: h}}>
    <svg className="edges" width={w} height={h} aria-hidden="true">{edges.sort((p, q) => rank[p[1].n.state] - rank[q[1].n.state]).map(([a, b]) => {
      const x1 = X(a) + W, y1 = Y(a) + H / 2, x2 = X(b), y2 = Y(b) + H / 2, xm = x1 + GX / 2
      const d = y2 - y1 < 2 * R ? `M${x1} ${y1}H${x2}` : `M${x1} ${y1}H${xm - R}Q${xm} ${y1} ${xm} ${y1 + R}V${y2 - R}Q${xm} ${y2} ${xm + R} ${y2}H${x2}`
      return <path key={b.n.key} d={d} className={b.n.state === 'run' ? 'flow' : b.n.state === 'done' ? 'dimL' : undefined}/>
    })}</svg>
    {placed.map(m => {
      const n = m.n, x = X(m), y = Y(m), unfolded = n.fold && open(n.key)
      const stat = n.state === 'run' ? <i className="dot run"/> : n.state === 'done' ? <span className="ck">✓</span> : n.state === 'fail' ? <i className="dot err"/> : null
      return <Fragment key={n.key}>
        <div className={'gnode ' + n.state + (n.job ? ' bg-job' : '') + (n.fold ? ' tk' : '')} style={{left: x, top: y, width: W, height: H}} title={n.hint}
          {...n.go && {role: 'button', tabIndex: 0, onClick: n.go, 'aria-label': [n.name, typeof n.sub === 'string' && n.sub, n.word, n.hint].filter(Boolean).join(' · '),
            onKeyDown: (e: KeyboardEvent) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); n.go!() } }}}>
          <span className="mi">{n.mark}</span>
          <span className="tx"><b>{n.name}</b><span title={n.fold && typeof n.sub === 'string' ? n.sub : undefined}>{n.sub}</span></span>
          <span className="st">{stat}{n.word}</span></div>
        {n.said && <button type="button" className="wire" style={{left: x - GX, top: y, width: GX, height: H}} title={say('조율자와 주고받은 말')} aria-label={say('{name}와 조율자가 주고받은 말', {name: n.name})} onClick={n.said}><Icon name="comment"/></button>}
        {n.job && (!n.job.ended_at || n.job.problem) && <div className="job-stop" style={{left: x, top: y + H + 3, width: W, height: H + 6}}>
          <JobControls job={n.job} conversation={view.id} run={data.run}/></div>}
        {n.fold && data.tasks.find(t => t.id === n.key)?.sessions.some(s => s.role === 'orchestrator') &&
          <button className="gexp" style={{left: x + W - 10, top: y + H / 2 - 10}} title={unfolded ? say('접기') : say('펼치기')}
            aria-label={n.key + ' ' + (unfolded ? say('접기') : say('펼치기'))} aria-expanded={unfolded}
            onClick={() => setFolds(f => ({...f, [n.key]: !unfolded}))}><Icon name={unfolded ? 'minus' : 'plus'}/></button>}
      </Fragment>
    })}
  </div></VisibleClock>
}

/** The agent graph view of the panel, read again on every event that can change it. */
export function AgentPanel({view, version, ...rest}: {view: View; version: string; compact: boolean; chat: (call?: number) => void; go: (path: string) => void}) {
  const agents = useRead<Agents>(conversationEndpoint(view.id) + '/agents', version)
  return <div className="pbody">
    {agents?.error && <ErrorBand stage={say('관계도')} text={agents.error}/>}
    {agents?.data && <AgentGraph view={view} data={agents.data} {...rest}/>}</div>
}
