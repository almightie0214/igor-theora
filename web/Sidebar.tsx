import { Fragment, useEffect, useRef, useState, type CSSProperties } from 'react'
import type { Account, AccountProvider, Project, Task } from './api'
import { taskDot, type Conversation } from './conversation'
import { isRunning, isStopped, taskPath, conversationPath } from './api'
import { relative } from './detail'
import { ProjectTaskActions } from './ProjectTaskActions'
import { Icon, IconButton } from './icons'
import { sections, type Section } from './route'
import { QuotaBars, useNow } from './Quota'

interface Props {
  conversations: Conversation[]; conversation: string; inbox: boolean
  project: string; projects: Project[]; selectProject: (project: string) => void
  tasks: Task[]; accounts: Account[]; providers: AccountProvider[]; current: string; unread: number
  navigate: (path: string) => void; collapse?: () => void; find?: () => void
}

const sectionIcons: Record<Section, Parameters<typeof Icon>[0]['name']> = {accounts:'user', models:'cube', permissions:'shield', mcp:'plug', skills:'book', usage:'chart', general:'sliders'}

/** The footer: each account's lowest remaining share; it opens, in place, the quota bars and the settings sections. */
function QuotaMenu({accounts, providers, navigate}: {accounts: Account[]; providers: AccountProvider[]; navigate: (path: string) => void}) {
  const [open, setOpen] = useState(false)
  const button = useRef<HTMLButtonElement>(null)
  const menu = useRef<HTMLDivElement>(null)
  const now = useNow()
  useEffect(() => {
    if (!open) return
    menu.current?.querySelector<HTMLElement>('[role=menuitem]')?.focus()
    function outside(e: PointerEvent) { if (!button.current?.parentElement?.contains(e.target as Node)) setOpen(false) }
    function key(e: KeyboardEvent) { if (e.key === 'Escape') { e.stopPropagation(); setOpen(false); button.current?.focus() } }
    document.addEventListener('pointerdown', outside)
    document.addEventListener('keydown', key, true)
    return () => { document.removeEventListener('pointerdown', outside); document.removeEventListener('keydown', key, true) }
  }, [open])
  const limited = accounts.flatMap(a => {
    const windows = a.logged_in && !a.auth_error ? (a.windows || []).filter(w => w.remaining_percent !== null) : []
    return windows.length ? [{a, windows, left: Math.round(Math.min(...windows.map(w => w.remaining_percent!)))}] : []
  })
  const problems = accounts.flatMap(a => a.auth_error ? [{a, text: a.account + ' 인증 파일 오류'}] : !a.logged_in ? [{a, text: a.provider + ' 로그인 없음'}] : [])
  const summary = [limited.map(q => q.a.account + ' ' + q.left + '%').join(' · ') + (limited.length ? ' 남음' : ''), ...problems.map(p => p.text)].filter(Boolean).join(' · ')
  const names = Object.fromEntries(providers.map(p => [p.id, p.name]))
  const groups = [...new Set(limited.map(q => q.a.provider))]
  return <div className="quota-menu">
    <button ref={button} className="srow quota" aria-haspopup="menu" aria-expanded={open} title={summary || '설정'} onClick={() => setOpen(!open)}>
      <Icon name="gauge"/><span className="quota-summary">{summary ? <>
        {limited.map((q, i) => <Fragment key={q.a.account}>{i > 0 && ' · '}{q.a.account} <b>{q.left}%</b></Fragment>)}{limited.length > 0 && ' 남음'}
        {problems.map(({a, text}, i) => <Fragment key={a.account || a.provider}>{(limited.length || i) > 0 && ' · '}<span><i className={'dot ' + (a.auth_error ? 'err' : 'warn')}/>{text}</span></Fragment>)}
      </> : '설정'}</span>
    </button>
    {open && <div ref={menu} className="menu-pop" role="menu" aria-label="계정 한도와 설정">
      {groups.map(p => <Fragment key={p}><h4>{names[p] || p}</h4>{limited.filter(q => q.a.provider === p).map(q =>
        <div className="acct" key={q.a.account}><div className="acct-name">{q.a.account}</div><QuotaBars windows={q.windows} now={now} short/></div>)}</Fragment>)}
      {groups.length > 0 && <hr/>}
      {Object.entries(sections).map(([id, label]) => <button key={id} className="item" role="menuitem" onClick={() => {
        setOpen(false)
        button.current?.focus()
        navigate('/settings/' + id)
      }}><Icon name={sectionIcons[id as Section]}/>{label}</button>)}
    </div>}
  </div>
}

const isWaiting = (t: Task) => t.display_status === 'waiting'
const needsLook = (t: Task) => isStopped(t) || isRunning(t) || isWaiting(t)
const taskNumber = (t: Task) => Number(t.id.slice(2))

export function conversationState(c: Conversation, stopped = false, running: Task[] = []) {
  return c.sandbox_pending ? ['run pulse','샌드박스 준비 중'] : c.status === 'working' ? ['run pulse','답하는 중'] : c.status === 'preparing' ? ['run pulse','준비 중'] : c.status === 'asking' ? ['warn',c.ask_kind === 'question' ? '답 기다림' : '허락 기다림'] :
    c.status === 'error' ? ['err','오류'] : c.unread ? ['ok','새 답'] : stopped ? ['ring err','Task 멈춤'] :
    running.length ? [taskDot(running[0]),running.length > 1 ? 'Task ' + running.length + '개 진행 중' : '회차 ' + running[0].round] : ['ring neu',relative(c.active_at)]
}

export function taskState(t: Task) {
  return t.archived ? '보관' : isRunning(t) ? (t.intervention_stage ? '무진전 신호' : '진행 중') : isStopped(t) ? '멈춤' : isWaiting(t) ? '대기' : '착륙'
}

function TaskRow({task: t, current, sub, open}: {task: Task; current: string; sub?: boolean; open: () => void}) {
  return <button className={'srow ' + (sub ? 'sub ' : '') + (t.id === current ? 'cur' : '')} title={t.id + ' ' + t.title}
    aria-current={t.id === current ? 'page' : undefined} onClick={open}>
    <span className="task-id">{t.id}</span><span className="t">{t.title}</span>
    <span className="r">{t.archived ? '보관됨' : isRunning(t) ? '회차 ' + t.round : relative(isWaiting(t) ? t.registered_at : t.ended_at || t.last_event_at)}</span>
    <span className={'dot ' + taskDot(t)} title={taskState(t)}/>
  </button>
}

/** One list: each conversation with the Tasks registered from it or linked to it underneath, and above it the Tasks no listed conversation holds. */
export function Sidebar(props: Props) {
  const {tasks, project, current, navigate} = props
  const [folds, setFolds] = useState<Record<string, boolean>>({})
  const scoped = project ? tasks.filter(t => t.repo === project) : tasks
  // The same link the conversation's own Task list uses, so a Task for another project still sits under the conversation that registered it.
  const rows = props.conversations.map(c => ({c, kids: tasks.filter(t => t.origin_conversation === c.id || t.id === c.task).sort((a,b) => taskNumber(a) - taskNumber(b))}))
  const held = new Set(rows.flatMap(r => r.kids.map(t => t.id)))
  const alone = scoped.filter(t => !held.has(t.id))
  const landed = alone.filter(t => t.display_status === 'stopped' && t.end_reason === 'passed')
    .sort((a,b) => (b.ended_at || '').localeCompare(a.ended_at || '')).slice(0, 5)
  const loose = [...alone.filter(isStopped), ...alone.filter(isRunning), ...alone.filter(isWaiting), ...landed, ...alone.filter(t => t.archived)]
  // Past the newest twenty, a conversation stays listed while one of its Tasks is stopped, running or waiting.
  const shown = rows.filter((r, i) => i < 20 || r.kids.some(needsLook))
  const actions = project && <ProjectTaskActions key={project} tasks={scoped}/>
  // One row is selected: the page the main area shows. A Task opened inside its conversation sits in the panel, so the conversation's row stands for both.
  const page = shown.some(r => r.c.id === props.conversation) ? '' : current
  const idWidth = tasks.reduce((width, t) => Math.max(width, t.id.length), 3)
  return <nav className="side" aria-label="옆 막대">
    <div className="proj">{props.collapse && <IconButton name="side" label="옆 막대 접기" onClick={props.collapse} />}
      <label className="pick"><select aria-label="프로젝트 고르기" value={project} onChange={e => props.selectProject(e.target.value)}>
        <option value="">전체</option>{props.projects.map(p => <option key={p.repo} value={p.repo}>{p.name}</option>)}
      </select></label>
    </div>
    <button className={'srow big ' + (!current && !props.conversation && !props.inbox ? 'cur' : '')} onClick={() => navigate('/')}><Icon name="newc"/><span className="t">새 대화</span></button>
    {props.find && <button className="srow" onClick={props.find}><Icon name="search"/><span className="t">찾기</span><kbd className="kbd">Ctrl K</kbd></button>}
    <button className={'srow ' + (props.inbox ? 'cur' : '')} onClick={() => navigate('/inbox')}><Icon name="inbox"/><span className="t">받은편지함</span>{props.unread > 0 && <span className="cnt">{props.unread}</span>}</button>
    <div className="task-scroll" style={{'--task-id-width': idWidth + 'ch'} as CSSProperties}>
      {/* The project's actions stay on the first title, whichever it is, so an open confirmation survives a Task arriving or leaving. */}
      {(loose.length > 0 || shown.length > 0) && <div className="shead section">{loose.length ? '대화 없는 Task' : '대화'}{actions}</div>}
      {loose.map(t => <TaskRow key={t.id} task={t} current={page} open={() => navigate(taskPath(t.id,t.origin_conversation))}/>)}
      {loose.length > 0 && shown.length > 0 && <div className="shead section">대화</div>}
      {shown.map(({c, kids}) => {
        const name = c.title || c.id
        const open = folds[c.id] ?? (props.conversation === c.id || kids.some(needsLook))
        const stopped = !open && kids.some(isStopped)
        const running = open ? [] : kids.filter(isRunning)
        // A folded conversation with nothing of its own to say shows what its Tasks are doing.
        const [dot, label] = conversationState(c, stopped, running)
        return <Fragment key={c.id}><div className="conv">
          {kids.length > 0 && <button className="fold" aria-expanded={open} aria-label={name + ' Task ' + (open ? '접기' : '펴기')}
            onClick={() => setFolds({...folds, [c.id]: !open})}><Icon name={open ? 'down' : 'chev'}/></button>}
          <button className={'srow ' + (props.conversation === c.id ? 'cur' : '')} aria-current={props.conversation === c.id ? 'page' : undefined} onClick={() => navigate(conversationPath(c.id))}>
            <span className="t">{name}</span><span className="r">{c.archived ? '보관됨' : label}</span><span className={'dot ' + dot}/></button></div>
          {/* Opening a Task inside its conversation restores an archived conversation, so under one the Task opens alone. */}
          {open && kids.map(t => <TaskRow key={t.id} task={t} current={page} sub open={() => navigate(taskPath(t.id,c.archived ? undefined : c.id))}/>)}
        </Fragment>
      })}
    </div>
    <div className="sfoot"><QuotaMenu accounts={props.accounts} providers={props.providers} navigate={navigate}/></div>
  </nav>
}
