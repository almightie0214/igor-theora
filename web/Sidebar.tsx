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
  navigate: (path: string) => void; collapse: () => void; find: () => void
}

const sectionIcons: Record<Section, Parameters<typeof Icon>[0]['name']> = {accounts:'user', models:'cube', permissions:'shield', mcp:'plug', usage:'chart', general:'sliders'}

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

export function Sidebar(props: Props) {
  const {tasks, project, current, navigate} = props
  const liveTasks = tasks.filter(t => !t.archived)
  const landed = liveTasks.filter(t => t.display_status === 'stopped' && t.end_reason === 'passed')
    .sort((a,b) => (b.ended_at || '').localeCompare(a.ended_at || '')).slice(0, 5)
  const groups = [
    {name: '멈춤', items: liveTasks.filter(isStopped)},
    {name: '진행 중', items: liveTasks.filter(isRunning)},
    {name: '대기', items: liveTasks.filter(t => t.display_status === 'waiting')},
    {name: '최근 착륙', items: landed},
    {name: '보관', items: tasks.filter(t => t.archived)},
  ].filter(g => g.items.length)
  const idWidth = tasks.reduce((width, t) => Math.max(width, t.id.length), 3)
  return <nav className="side" aria-label="옆 막대">
    <div className="proj"><IconButton name="side" label="옆 막대 접기" onClick={props.collapse} />
      <label className="pick"><select aria-label="프로젝트 고르기" value={project} onChange={e => props.selectProject(e.target.value)}>
        <option value="">전체</option>{props.projects.map(p => <option key={p.repo} value={p.repo}>{p.name}</option>)}
      </select></label>
    </div>
    <button className={'srow big ' + (!current && !props.conversation && !props.inbox ? 'cur' : '')} onClick={() => navigate('/')}><Icon name="newc"/><span className="t">새 대화</span></button>
    <button className="srow" onClick={props.find}><Icon name="search"/><span className="t">찾기</span><kbd className="kbd">Ctrl K</kbd></button>
    <button className={'srow ' + (props.inbox ? 'cur' : '')} onClick={() => navigate('/inbox')}><Icon name="inbox"/><span className="t">받은편지함</span>{props.unread > 0 && <span className="cnt">{props.unread}</span>}</button>
    <div className="task-scroll" style={{'--task-id-width': idWidth + 'ch'} as CSSProperties}>{groups.length > 0 && <div className="shead section">Task
      {project && <ProjectTaskActions key={project} tasks={tasks}/>}</div>}
      {groups.map(g => <Fragment key={g.name}><div className="shead group-name">{g.name}</div>
        {g.items.map(t => <button key={t.id} className={'srow ' + (t.id === current ? 'cur' : '')} title={t.id + ' ' + t.title}
            aria-current={t.id === current ? 'page' : undefined} onClick={() => navigate(taskPath(t.id,t.origin_conversation))}>
            <span className="task-id">{t.id}</span><span className="t">{t.title}</span>
            <span className="r">{t.archived ? '보관됨' : isRunning(t) ? '회차 ' + t.round : relative(t.display_status === 'waiting' ? t.registered_at : t.ended_at || t.last_event_at)}</span>
            <span className={'dot ' + taskDot(t)} title={isRunning(t) && t.intervention_stage ? '무진전 신호' : g.name}/>
          </button>)}
      </Fragment>)}
      {props.conversations.length > 0 && <div className="shead section">대화</div>}
      {props.conversations.slice(0,20).map(c => {
        const [dot, label] = c.status === 'working' ? ['run pulse','답하는 중'] : c.status === 'preparing' ? ['run pulse','준비 중'] : c.status === 'asking' ? ['warn',c.ask_kind === 'question' ? '답 기다림' : '허락 기다림'] :
          c.status === 'error' ? ['err','오류'] : c.unread ? ['ok','새 답'] : ['ring neu',relative(c.active_at)]
        return <button key={c.id} className={'srow ' + (props.conversation === c.id ? 'cur' : '')} onClick={() => navigate(conversationPath(c.id))}>
          <span className="t">{c.title || c.id}</span><span className="r">{c.archived ? '보관됨' : label}</span><span className={'dot ' + dot}/></button>
      })}
    </div>
    <div className="sfoot"><QuotaMenu accounts={props.accounts} providers={props.providers} navigate={navigate}/></div>
  </nav>
}
