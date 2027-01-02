import { useContext, useState, type KeyboardEvent, type ReactNode } from 'react'
import { act, actions, keyNow, tip, type ActionId } from './actions'
import { isRunning, panelPath, taskPath, type Task } from './api'
import { Dot, type Attentions } from './attention'
import type { Asking } from './Chat'
import { changesPath } from './comparison'
import { taskDot, type Changed, type View } from './conversation'
import { timeOf } from './detail'
import { base, fileShape } from './files'
import { Icon, IconButton } from './icons'
import { Link } from './Link'
import { Leads } from './open'
import { pagePath, shortOf, type Pages } from './pages'
import { ErrorBand } from './Panel'
import { openUnder, type Line } from './PointMenu'
import { usePreferences } from './preferences'
import { PullLine } from './PullLine'
import { hideSecrets, oneLine } from './Secret'
import { commandLines } from './shellMenu'
import { Lines } from './Summary'
import { say } from './text'
import { useMade, type Made } from './useMade'
import type { Shells } from './useShells'
import { VisibleClock } from './VisibleClock'
import { WorkTime } from './Working'

const few = 12, pulse = <i className="dot s6 run pulse"/>

interface NewTabProps {
  view: View; changed?: Changed; tasks: Task[]; shells?: Shells; pages?: Pages; live: Attentions; asking: Asking
  navigate: (path: string) => void; openFile: (path: string) => void
  shellLines: (open: (kind: string) => void) => Line[]
}

/** What the panel can open, while nothing stands in front of it. The arrow keys go from one to the next. */
export function NewTab({view, changed, tasks, shells, pages: open, live, asking, navigate, openFile, shellLines}: NewTabProps) {
  const [all, setAll] = useState(false)
  const read = useMade(view), {made = [], pages = []} = read?.data ?? {}
  const {shell: kind, shells: kinds} = usePreferences(), leads = useContext(Leads).files!
  async function choose(pressed: Element) {
    const commands = await commandLines(view.id, leads.shells)
    openUnder(pressed, say('셸 고르기'), [shellLines(leads.shells.open), commands])
  }
  const todo = view.todos.filter(t => t.status !== 'done').length
  function step(e: KeyboardEvent<HTMLElement>) {
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
    e.preventDefault()
    const rows = [...e.currentTarget.querySelectorAll<HTMLElement>('.nrow')], at = rows.indexOf(document.activeElement as HTMLElement), by = e.key === 'ArrowDown' ? 1 : -1
    rows[at < 0 && by < 0 ? rows.length - 1 : (at + by + rows.length) % rows.length].focus()
  }
  const row = (id: ActionId, about?: ReactNode, name = actions[id].name, off = '') => <Row mark={<Icon name={actions[id].icon!}/>} name={name} off={off} title={off || keyNow(id) && tip(name, id)} about={about} run={() => act(id)}/>
  const running = [
    ...(shells?.shells ?? []).filter(s => !s.end).map(s => <Row key={'shell' + s.n} mark={s.running ? pulse : <i className="dot s6 ok"/>} name={s.name} about={s.running} run={() => navigate(panelPath(view.id, 'terminal', {shell: s.n, run: shells!.run}))}/>),
    ...view.jobs.map(j => <Row key={'job' + j.n} mark={pulse} name={oneLine(j.command)} about={<WorkTime since={j.started_at}/>} run={() => navigate(panelPath(view.id, 'terminal', {job: j.n, run: view.run}))}/>),
    ...(open?.pages ?? []).map(p => <Row key={'page' + p.id} mark={p.wants ? <Dot at={{state: 'wait'}}/> : <Icon name="globe"/>} priv name={oneLine(p.title) || shortOf(p.address)} about={p.title && <span className="priv">{shortOf(p.address)}</span>} run={() => navigate(pagePath(view.id, p))}/>),
    ...view.reviewing ? [<Row key="review" mark={pulse} name={say('변경 검토')} about={<WorkTime since={view.reviewing.at}/>} run={() => navigate(changesPath(view.id, view.reviewing!.range))}/>] : [],
    ...tasks.filter(isRunning).map(t => <Row key={t.id} mark={<i className={'dot s6 ' + taskDot(t)}/>} priv name={t.id + ' ' + t.title} about={t.started_at && <WorkTime since={t.started_at}/>} run={() => navigate(taskPath(t.id, view.id))}/>),
  ]
  const thing = ({kind, name, id}: Made) => kind === 'file' ? <Row key={'file' + name} mark={<Icon name={fileShape(name)}/>} name={base(name)} about={name} title={name} run={() => openFile(name)}/>
    : kind === 'visual' ? <Row key={'visual' + id} mark={<Icon name="expand"/>} name={name} about={say('시각화')} run={() => navigate(panelPath(view.id, 'visual', {id: id!, name}))}/>
    : <Row key={'canvas' + name} mark={<Icon name="canvas"/>} name={name} about={say('캔버스')} run={() => navigate(panelPath(view.id, 'canvas', {frame: name}))}/>
  return <div className="newpage" onKeyDown={step}><div className="newin">
    <PullLine view={view}/>
    <h4>{say('열기')}</h4>
    {row('files')}
    {row('changes', !!changed?.files && <><Lines changed={changed}/>{' · '}{say('파일 {n}개', {n: changed.files})}</>)}
    {row('github')}
    <div className="nduo">{row('newTerminal', kinds.find(k => k.id === (kind || kinds[0].id))?.name, say('터미널'))}
      {kinds.length > 0 && <IconButton name="down" label={say('셸 고르기')} aria-haspopup="menu" onClick={e => void choose(e.currentTarget)}/>}</div>
    {row('browser')}
    {row('todos', todo || undefined)}
    {row('canvas', view.canvas.frames > 0 && say('화면 {n}개', {n: view.canvas.frames}))}
    {row('agents')}
    {row('time')}
    {row('question', undefined, say('새 곁질문'), asking.barred)}
    {view.sides.length > 0 && <><h4>{say('곁질문')}</h4>{view.sides.map(({id, title, at}) =>
      <Row key={id} mark={live[id] && live[id].state !== 'seen' ? <Dot at={live[id]}/> : <Icon name="ask"/>} name={title} about={<time dateTime={at}>{timeOf(at)}</time>} run={() => navigate(panelPath(view.id, 'side', {chat: id}))}/>)}</>}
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

function Row({mark, name, priv, title, off, about, run}: {mark: ReactNode; name: string; /** Not for others who look at the screen. */ priv?: true; title?: string; /** Why it cannot be opened. */ off?: string; about?: ReactNode; run: () => void}) {
  return <button type="button" className="nrow" title={title} disabled={!!off} onClick={run}>{mark}<span className={priv ? 'ell priv' : 'ell'}>{name}</span>{about && <span className="sub">{about}</span>}</button>
}
