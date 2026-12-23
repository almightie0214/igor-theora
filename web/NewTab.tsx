import { useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { act, actions, tip, type ActionId } from './actions'
import { conversationEndpoint, isRunning, panelPath, taskPath, type Task } from './api'
import { taskDot, type Changed, type View } from './conversation'
import { Icon } from './icons'
import { Link } from './Link'
import { ErrorBand } from './Panel'
import { hideSecrets, oneLine } from './Secret'
import { Lines } from './Summary'
import { say } from './text'
import { useRead } from './useRead'
import type { Shells } from './useShells'
import { VisibleClock } from './VisibleClock'
import { WorkTime } from './Working'

/** GET /api/conversations/{id}/overview: what the conversation made and the pages of the web it read, the newest first. */
interface Made { kind: 'file' | 'visual' | 'canvas'; name: string; id?: number }
interface Overview { made: Made[]; pages: string[] }

const few = 12, pulse = <i className="dot s6 run pulse"/>
const base = (path: string) => path.split(/[\\/]/).pop()!
export const isImage = (path: string) => /\.(png|jpe?g|gif|webp|svg|bmp|ico|avif)$/i.test(path)

interface NewTabProps {
  view: View; changed?: Changed; tasks: Task[]; shells?: Shells
  navigate: (path: string) => void; openFile: (path: string) => void
}

/** What the panel can open, while nothing stands in front of it. The arrow keys go from one to the next. */
export function NewTab({view, changed, tasks, shells, navigate, openFile}: NewTabProps) {
  const [all, setAll] = useState(false)
  // Read once, and again when a turn has ended.
  const working = view.status === 'working' || view.status === 'preparing' || view.status === 'asking', was = useRef(working), ended = useRef(0)
  if (was.current && !working) ended.current++
  was.current = working
  const read = useRead<Overview>(conversationEndpoint(view.id) + '/overview', ended.current), {made = [], pages = []} = read?.data ?? {}
  const todo = view.todos.filter(t => t.status !== 'done').length
  function step(e: KeyboardEvent<HTMLElement>) {
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
    e.preventDefault()
    const rows = [...e.currentTarget.querySelectorAll<HTMLElement>('.nrow')], at = rows.indexOf(document.activeElement as HTMLElement), by = e.key === 'ArrowDown' ? 1 : -1
    rows[at < 0 && by < 0 ? rows.length - 1 : (at + by + rows.length) % rows.length].focus()
  }
  const row = (id: ActionId, about?: ReactNode, name = actions[id].name) => <Row mark={<Icon name={actions[id].icon!}/>} name={name} title={actions[id].key && tip(name, id)} about={about} run={() => act(id)}/>
  const running = [
    ...(shells?.shells ?? []).filter(s => !s.end).map(s => <Row key={'shell' + s.n} mark={s.busy ? pulse : <i className="dot s6 ok"/>} name={s.name} run={() => navigate(panelPath(view.id, 'terminal', {shell: s.n, run: shells!.run}))}/>),
    ...view.jobs.map(j => <Row key={'job' + j.n} mark={pulse} name={oneLine(j.command)} about={<WorkTime since={j.started_at}/>} run={() => navigate(panelPath(view.id, 'terminal', {job: j.n, run: view.run}))}/>),
    ...tasks.filter(isRunning).map(t => <Row key={t.id} mark={<i className={'dot s6 ' + taskDot(t)}/>} name={t.id + ' ' + t.title} about={t.started_at && <WorkTime since={t.started_at}/>} run={() => navigate(taskPath(t.id, view.id))}/>),
  ]
  const thing = ({kind, name, id}: Made) => kind === 'file' ? <Row key={'file' + name} mark={<Icon name={isImage(name) ? 'image' : 'file'}/>} name={base(name)} about={name} title={name} run={() => openFile(name)}/>
    : kind === 'visual' ? <Row key={'visual' + id} mark={<Icon name="expand"/>} name={name} about={say('시각화')} run={() => navigate(panelPath(view.id, 'visual', {id: id!, name}))}/>
    : <Row key={'canvas' + name} mark={<Icon name="canvas"/>} name={name} about={say('캔버스')} run={() => navigate(panelPath(view.id, 'canvas', {frame: name}))}/>
  return <div className="newpage" onKeyDown={step}><div className="newin">
    <h4>{say('열기')}</h4>
    {row('findFile', undefined, say('파일'))}
    {row('changes', !!changed?.files && <><Lines changed={changed}/>{' · '}{say('파일 {n}개', {n: changed.files})}</>)}
    {row('newTerminal', undefined, say('터미널'))}
    {row('todos', todo || undefined)}
    {row('canvas', view.canvas.frames > 0 && say('화면 {n}개', {n: view.canvas.frames}))}
    {row('agents')}
    {running.length > 0 && <VisibleClock active><h4>{say('도는 것')}</h4>{running}</VisibleClock>}
    {made.length > 0 && <><h4>{say('만든 것')}</h4>{(all ? made : made.slice(0, few)).map(thing)}
      {!all && made.length > few && <button type="button" className="nrow all" onClick={() => setAll(true)}>{say('모두 보기 · {n}', {n: made.length})}</button>}</>}
    {pages.length > 0 && <><h4>{say('읽은 웹 주소')}</h4>{pages.map(page => {
      const {host, pathname, search} = new URL(page), at = pathname + search
      return <Link key={page} to={{kind: 'web', address: page}} className="nrow"><Icon name="globe"/><span className="ell">{host}</span>{at !== '/' && <span className="sub">{hideSecrets(at)}</span>}</Link>
    })}</>}
    {read?.error && <ErrorBand stage={say('만든 것')} text={read.error}/>}
  </div></div>
}

function Row({mark, name, title, about, run}: {mark: ReactNode; name: string; title?: string; about?: ReactNode; run: () => void}) {
  return <button type="button" className="nrow" title={title} onClick={run}>{mark}<span className="ell">{name}</span>{about && <span className="sub">{about}</span>}</button>
}
