import { useEffect, useState, type ReactNode } from 'react'
import { isRunning, taskEndpoint, type Task } from './api'
import { unmarked } from './ChatOutline'
import { taskDot } from './conversation'
import { Elapsed, pieceName, stepOf, steps, type Detail, type Piece } from './detail'
import { watchTask } from './events'
import { Icon, IconButton } from './icons'
import { modelLabel } from './ModelPicker'
import { pieceLabels } from './progress'
import { say } from './text'
import { hasTokens, TokenUsage } from './TokenUsage'
import { useRead } from './useRead'
import { VisibleClock } from './VisibleClock'
import './stages.css'

/** How far a Task came: its steps with the one it is at, and in a line what it took so far. */
export function Strip({detail}: {detail: Detail}) {
  const {summary: task, pieces, stage} = detail, live = isRunning(task), over = task.end_reason === 'passed'
  const at = over ? steps.length : task.needs_approval || detail.landing_pending || task.end_reason === 'review_ready' ? 4 : stepOf(stage?.name, pieces.length)
  const parts = pieces.filter(p => p.status !== 'stopped')
  const facts: ReactNode[] = [task.round > 0 && say('회차 {n}', {n: task.round}),
    parts.length > 0 && say('조각 {n}개 중 {m}개', {n: parts.length, m: parts.filter(p => p.status === 'done').length}),
    task.started_at && (live || task.ended_at) && <Elapsed start={task.started_at} end={task.ended_at}/>, hasTokens(task.usage) && <TokenUsage usage={task.usage}/>].filter(Boolean)
  return <div className="strip"><ol>{steps.map((name, i) => <li key={name} className={i === at ? 'at' : i < at ? 'over' : ''} aria-current={i === at ? 'step' : undefined}>
    {i < at ? <Icon name="check"/> : i === at && <i className={'dot ' + taskDot(task)}/>}{name}</li>)}</ol>
    {facts.length > 0 && <span className="facts">{facts.map((fact, i) => <span key={i}>{fact}</span>)}</span>}</div>
}

const pieceDot = (p: Piece, live: boolean) => p.status === 'done' ? 'ok' : p.status === 'running' ? live ? 'run pulse' : 'ring neu' : p.status === 'asking' ? live ? 'warn' : 'ring neu' : p.status === 'canceled' || p.status === 'stopped' ? 'ring neu' : 'err'

/** The steps and the pieces of a Task. */
function Stages({detail, open}: {detail: Detail; open: (piece: string) => void}) {
  const live = isRunning(detail.summary)
  return <><Strip detail={detail}/>{detail.pieces.length > 0 && <div className="stage-pieces">{detail.pieces.map(p => {
    const model = detail.sessions.findLast(s => s.piece === p.id && s.role === 'implementer')?.model
    return <button type="button" key={p.id} onClick={() => open(p.id)}><i className={'dot ' + pieceDot(p, live)}/><b>{pieceName(p.id)}</b><span className="tt">{unmarked(p.description)}</span>
      {model && <small>{modelLabel(model, '')}</small>}<small>{pieceLabels[p.status] ?? p.status}</small></button>
  })}</div>}</>
}

/** A Task as a line of a conversation that opens to its steps. Only an open one is read, and again when something in the Task changes. */
export function TaskCard({id, task, children, open}: {id: string; task?: Task; children: ReactNode; open: (piece: string) => void}) {
  const [shown, setShown] = useState(false), [version, setVersion] = useState(0)
  useEffect(() => shown ? watchTask(id, () => setVersion(v => v + 1)) : undefined, [id, shown])
  const read = useRead<Detail>(shown ? taskEndpoint(id) : '', version + ' ' + task?.display_status)
  return <div className="task-card"><div className="tline-row">
    <IconButton name={shown ? 'down' : 'chev'} label={shown ? say('접기') : say('단계 펴기')} aria-expanded={shown} onClick={() => setShown(!shown)}/>{children}</div>
    {shown && <div className="task-stages">{read?.error && <p role="alert">{read.error}</p>}
      {read?.data && <VisibleClock active={isRunning(read.data.summary)}><Stages detail={read.data} open={open}/></VisibleClock>}</div>}</div>
}
