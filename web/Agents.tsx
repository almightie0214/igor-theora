import { JobControls, type Job } from './Sandbox'
import { Fragment, useState, type CSSProperties, type KeyboardEvent, type ReactNode } from 'react'
import { conversationEndpoint, endReason, isRunning, isStopped, panelPath, roleName, taskPath, type Task } from './api'
import { modes, type View } from './conversation'
import { Elapsed, timeOf } from './detail'
import { Icon } from './icons'
import { ErrorBand, VisibleClock } from './Panel'
import { useRead } from './useRead'
import './agents.css'

interface RoleModel { role: string; provider: string; model: string; calls: number; last_at: string; call: number | null }
interface AgentSession { id: number; role: string; piece: string | null; started_at: string; ended_at: string | null; provider: string; model: string }
interface AgentTask extends Task { sessions: AgentSession[]; pieces: {id: string; status: string; reviews: number}[] }
/** GET /api/conversations/{id}/agents */
export interface Agents { run: string; roles: RoleModel[]; tasks: AgentTask[]; background: Job[] }

type State = 'run' | 'done' | 'fail' | ''
interface Node {
  key: string; mark: [string, string]; name: string; sub: ReactNode; state: State; word: string
  job?: Job; go?: () => void; hint?: string; kids: Node[]; fold?: boolean // fold: a Task, its sessions behind +/−
}

const brands: [string, string, string][] = [['opus', 'O', '#c96442'], ['sonnet', 'S', '#a8573c'], ['haiku', 'H', '#b8664a'], ['gpt', 'G', '#10a37f']]
const mark = (model: string): [string, string] =>
  brands.find(([k]) => model.toLowerCase().includes(k))?.slice(1) as [string, string] ?? [(model[0] || '?').toUpperCase(), '#55555e']
const words: Record<State, string> = {run: '도는 중', done: '끝남', fail: '멈춤', '': ''}
const roleNames: Record<string, string> = {reader: '읽는 모델'}
const readerOrder = ['reader', 'judge', 'design-review']

/** The conversation's agents as a tree: background commands, reading models, then Tasks with their sessions. */
function tree(view: View, data: Agents, open: (id: string) => boolean, chat: (call?: number) => void, go: (path: string) => void): Node {
  const assistant = data.roles.find(r => r.role === 'assistant')?.model || view.model.model
  const busy = ['working', 'preparing', 'asking'].includes(view.status)
  const node = (n: Partial<Node> & Pick<Node, 'key' | 'name' | 'sub'>): Node =>
    ({mark: ['?', '#55555e'], state: '', word: words[n.state || ''], kids: [], ...n})
  const jobs = data.background.map(j => {
    const state: State = !j.ended_at ? 'run' : j.exit_code || j.stopped ? 'fail' : 'done'
    return node({key: 'bg' + j.n, job: j, mark: ['>_', '#55555e'], name: j.command, sub: <Elapsed start={j.started_at} end={j.ended_at ?? null}/>, state,
      word: state === 'fail' && !j.stopped ? 'exit ' + j.exit_code : words[state],
      go: () => go(panelPath(view.id, 'terminal', {job: j.n})), hint: '누르면 출력 보기 (터미널)'})
  })
  const readers = readerOrder.flatMap(role => data.roles.filter(r => r.role === role)).map(r => node({key: 'role-' + r.role, mark: mark(r.model),
    name: roleNames[r.role] ?? roleName(r.role), sub: r.model + ' · ' + timeOf(r.last_at), word: r.calls + '회',
    go: r.call ? () => chat(r.call!) : undefined, hint: '누르면 그 도구 호출로'}))
  const tasks = data.tasks.map(t => {
    const live = isRunning(t), path = taskPath(t.id, view.id)
    // A session or piece left open by a Task that no longer runs was cut off.
    const session = (s?: AgentSession): State => !s ? '' : s.ended_at ? 'done' : live ? 'run' : 'fail'
    const piecePath = (id: string) => path + '/piece/' + encodeURIComponent(id)
    const last = (role: string, piece: string | null) => t.sessions.findLast(s => s.role === role && s.piece === piece)
    const orchestrators = t.sessions.filter(s => s.role === 'orchestrator'), orchestrator = orchestrators.at(-1)
    const pieces = t.pieces.map(p => {
      const implementer = last('implementer', p.id), reviewer = last('reviewer', p.id)
      const state: State = p.status === 'running' || p.status === 'asking' ? (live ? 'run' : 'fail') : p.status === 'done' ? 'done' : 'fail'
      return node({key: t.id + '/' + p.id, mark: mark(implementer?.model || ''), name: p.id + ' · 구현자', sub: [implementer?.model, '리뷰 ' + p.reviews].filter(Boolean).join(' · '),
        state, go: () => go(piecePath(p.id)), hint: '누르면 조각 상세',
        kids: reviewer ? [node({key: t.id + '/' + p.id + '/r', mark: mark(reviewer.model), name: p.id + ' · 리뷰어', sub: reviewer.model,
          state: session(reviewer), go: () => go(piecePath(p.id)), hint: '누르면 조각 상세'})] : []})
    })
    const final = last('reviewer', null)
    const state: State = live ? 'run' : t.end_reason === 'passed' ? 'done' : isStopped(t) ? 'fail' : ''
    return node({key: t.id, mark: ['T', 'var(--accent)'], name: t.id + ' ' + t.title, fold: true,
      sub: [t.ended_at && endReason(t.end_reason), t.round > 0 && '회차 ' + t.round].filter(Boolean).join(' · ') || '기다림', state,
      go: () => go(path), hint: '누르면 Task 보기',
      kids: !orchestrator || !open(t.id) ? [] : [node({key: t.id + '/o', mark: mark(orchestrator.model), name: roleName('orchestrator'),
        sub: [orchestrator.model, '세션 ' + orchestrators.length].filter(Boolean).join(' · '), state: session(orchestrator), go: () => go(path), hint: '누르면 Task 진행 탭',
        kids: [...pieces, ...final ? [node({key: t.id + '/final', mark: mark(final.model), name: roleName('reviewer', null), sub: final.model,
          state: session(final), go: () => go(path), hint: '누르면 Task 진행 탭'})] : []]})],
    })
  })
  return node({key: 'root', mark: mark(assistant), name: '대화 도우미', sub: assistant + ' · ' + modes[view.mode],
    state: busy ? 'run' : view.status === 'error' ? 'fail' : '',
    word: view.sandbox_pending ? '샌드박스 준비 중' : {working: '답하는 중', preparing: '준비 중', asking: '묻는 중', error: '오류'}[view.status] || '',
    go: () => chat(), hint: '누르면 대화 맨 아래로', kids: [...jobs, ...readers, ...tasks]})
}

/** §7 agent graph: a simple tree, one column per depth with siblings stacked, SVG elbows under HTML cards. */
export function AgentGraph({view, data, compact, chat, go}: {view: View; data: Agents; compact: boolean; chat: (call?: number) => void; go: (path: string) => void}) {
  const [folds, setFolds] = useState<Record<string, boolean>>({})
  // An ended Task starts folded.
  const open = (id: string) => folds[id] ?? data.tasks.some(t => t.id === id && isRunning(t))
  const root = tree(view, data, open, chat, go)
  const W = data.background.length ? (compact ? 150 : 206) : (compact ? 184 : 216), H = 52, GX = compact ? 28 : 36, GY = 10, PAD = 12, R = 6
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
          <span className="mi" style={{'--k': n.mark[1]} as CSSProperties}>{n.mark[0]}</span>
          <span className="tx"><b>{n.name}</b><span>{n.sub}</span></span>
          <span className="st">{stat}{n.word}</span></div>
        {n.job && (!n.job.ended_at || n.job.problem) && <div className="job-stop" style={{left: x, top: y + H + 3, width: W, height: H + 6}}>
          <JobControls job={n.job} conversation={view.id} run={data.run}/></div>}
        {n.fold && data.tasks.find(t => t.id === n.key)?.sessions.some(s => s.role === 'orchestrator') &&
          <button className="gexp" style={{left: x + W - 10, top: y + H / 2 - 10}} title={unfolded ? '접기' : '펼치기'}
            aria-label={n.key + ' ' + (unfolded ? '접기' : '펼치기')} aria-expanded={unfolded}
            onClick={() => setFolds(f => ({...f, [n.key]: !unfolded}))}><Icon name={unfolded ? 'minus' : 'plus'}/></button>}
      </Fragment>
    })}
  </div></VisibleClock>
}

/** The agent graph view of the panel, read again on every event that can change it. */
export function AgentPanel({view, version, ...rest}: {view: View; version: string; compact: boolean; chat: (call?: number) => void; go: (path: string) => void}) {
  const agents = useRead<Agents>(conversationEndpoint(view.id) + '/agents', version)
  return <div className="pbody">
    {agents?.error && <ErrorBand stage="관계도" text={agents.error}/>}
    {agents?.data && <AgentGraph view={view} data={agents.data} {...rest}/>}</div>
}
