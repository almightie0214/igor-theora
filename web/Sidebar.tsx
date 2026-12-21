import { Fragment, useEffect, useRef, useState, type CSSProperties, type ReactNode } from 'react'
import type { Account, AccountProvider, Project, Task } from './api'
import { taskDot, type Conversation } from './conversation'
import { accountName, errorText, isRunning, isStopped, request, taskPath, conversationPath } from './api'
import { useContextMenu } from './menu'
import { readPreference, savePreference } from './layout'
import { ErrorBand } from './Panel'
import { relative } from './detail'
import { ProjectTaskActions } from './ProjectTaskActions'
import { Icon, IconButton } from './icons'
import { sections, type Section } from './route'
import { QuotaBars, useNow } from './Quota'

interface Props {
  archive: (id: string) => Promise<void>
  conversations: Conversation[]; conversation: string; inbox: boolean
  project: string; projects: Project[]; selectProject: (project: string) => void
  tasks: Task[]; accounts: Account[]; providers: AccountProvider[]; current: string; unread: number
  navigate: (path: string) => void; collapse?: () => void; find?: () => void
}

const sectionIcons: Record<Section, Parameters<typeof Icon>[0]['name']> = {accounts:'user', models:'cube', permissions:'shield', mcp:'plug', skills:'book', tokens:'chart', general:'sliders'}

/** The quota panel shares the settings menu's lifetime but scrolls independently. */
function QuotaMenu({accounts, providers, navigate}: {accounts: Account[]; providers: AccountProvider[]; navigate: (path: string) => void}) {
  const [open, setOpen] = useState(false)
  const button = useRef<HTMLButtonElement>(null)
  const menu = useRef<HTMLDivElement>(null)
  const now = useNow()
  const [checking, setChecking] = useState(false)
  const [failure, setFailure] = useState('')
  const [failures, setFailures] = useState<Record<string, string>>({})
  // The new limits arrive through the settings event the server sends after asking the providers.
  async function recheck() {
    setChecking(true); setFailure('')
    try { setFailures((await request<{errors: Record<string, string>}>('/api/accounts/refresh', {})).errors || {}) }
    catch (e) { setFailure(errorText(e)) }
    finally { setChecking(false) }
  }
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
    return windows.length ? [{a, windows, left: Math.min(...windows.map(w => w.remaining_percent!))}] : []
  })
  const names = Object.fromEntries(providers.map(p => [p.id, p.name]))
  const groups = [...new Set(limited.map(q => q.a.provider))]
  // The button marks only what a person must fix; a spent limit needs nothing, as roles move to their next model.
  const problems = accounts.flatMap(a => a.auth_error ? [accountName(a)+' 인증 파일 오류'] : !a.logged_in ? [(names[a.provider] || a.provider)+' 로그인 없음'] : [])
  return <div className="quota-menu">
    <button ref={button} className="srow quota" aria-haspopup="menu" aria-expanded={open} title={problems.join(' · ') || '설정'} onClick={() => setOpen(!open)}>
      <Icon name="gear"/>설정
      {!!problems.length && <Icon name="alert" className="quota-alert"/>}
    </button>
    {open && <div ref={menu} className="menu-pop">
      <div role="menu" aria-label="설정">
        {Object.entries(sections).map(([id, label]) => <button key={id} className="item" role="menuitem" onClick={() => {
          setOpen(false)
          button.current?.focus()
          navigate('/settings/' + id)
        }}><Icon name={sectionIcons[id as Section]}/>{label}</button>)}
      </div>
      {!!groups.length && <section className="quota-panel" aria-label="사용량" tabIndex={0}>
        <h3>사용량<IconButton name="refresh" className={checking ? 'spin' : ''} label="한도 다시 조회" disabled={checking} onClick={() => void recheck()}/></h3>
        {failure && <p className="quota-error" role="alert">{failure}</p>}
        {groups.map(p => <Fragment key={p}><h4>{names[p] || p}</h4>{limited.filter(q => q.a.provider === p).map(q =>
          <div className="acct" key={q.a.account}><div className="acct-name">{accountName(q.a)}</div><QuotaBars windows={q.windows} now={now} short/>
            {failures[q.a.account] && <p className="quota-error" role="alert">{failures[q.a.account]}</p>}</div>)}</Fragment>)}
      </section>}
    </div>}
  </div>
}

const isWaiting = (t: Task) => t.display_status === 'waiting'
const needsLook = (t: Task) => isStopped(t) || isRunning(t) || isWaiting(t)
const taskNumber = (t: Task) => Number(t.id.slice(2))

export function conversationState(c: Conversation, stopped = false, running: Task[] = []) {
  return c.sandbox_pending ? ['run pulse','샌드박스 준비 중'] : c.status === 'working' ? ['run pulse','답하는 중'] : c.status === 'preparing' ? ['run pulse','준비 중'] : c.status === 'asking' ? ['warn',c.ask_kind === 'question' ? '답 기다림' : '허락 기다림'] :
    c.status === 'error' ? ['err','오류'] : c.unread ? ['ok','새 답'] : stopped ? ['ring err','Task 멈춤'] :
    running.length ? [taskDot(running[0]),running.length > 1 ? 'Task ' + running.length + '개 진행 중' : '회차 ' + running[0].round] : ['','']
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

const activeChat = (c: Conversation) => ['working','preparing','asking'].includes(c.status)

function ConversationRow({c, current, dot, label, navigate, archive, pinned, togglePin, children}: Pick<Props, 'navigate' | 'archive'> & {
  c: Conversation; current: boolean; dot: string; label: string; pinned: boolean; togglePin: () => void; children: ReactNode
}) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const pin = pinned ? '고정 해제' : '상단 고정'
  const {show, box, trigger, onKeyDown, choose} = useContextMenu<HTMLDivElement>(() => navigate(conversationPath(c.id)), !activeChat(c) && !busy)
  const status = busy ? '보관 중' : label
  async function archiveChat() {
    setBusy(true)
    setError('')
    try { await archive(c.id) }
    catch (e) { setError(errorText(e)) }
    finally { setBusy(false) }
  }
  return <>
    <div className="conv" ref={box} onKeyDown={onKeyDown}>
      {children}
      <button className={'srow ' + (current ? 'cur' : '')} aria-current={current ? 'page' : undefined} {...trigger}>
        <span className="t">{c.title || c.id}</span>
        {status && <span className="r">{status}</span>}
        {dot && <span className={'dot ' + dot}/>}
      </button>
      <IconButton className="pin" name={pinned ? 'unpin' : 'pin'} label={(c.title || c.id) + ' ' + pin} title={pin} aria-pressed={pinned} disabled={busy} onClick={togglePin}/>
      {show && <span className="menu on card archive-menu" role="menu" aria-label={c.title || c.id}>
        <button role="menuitem" onClick={() => choose(togglePin)}>{pin}</button>
        <button role="menuitem" onClick={() => choose(archiveChat)}>대화 보관</button>
      </span>}
    </div>
    {error && <ErrorBand stage="보관" text={error}/>}
  </>
}

function readPins(): Set<string> {
  try {
    const value = JSON.parse(readPreference('theora.pinned') || '[]')
    if (Array.isArray(value)) return new Set(value.filter(id => typeof id === 'string'))
  } catch { /* Ignore malformed preferences. */ }
  return new Set()
}

const filters = {all:'전체', active:'진행 중', attention:'확인 필요'} as const

/** Keep linked Tasks under their conversation even when a filter hides it. */
export function Sidebar(props: Props) {
  const {tasks, project, current, navigate} = props
  const [folds, setFolds] = useState<Record<string, boolean>>({})
  const [pins, setPins] = useState(readPins)
  const [filter, setFilter] = useState<keyof typeof filters>('all')
  const [grouped, setGrouped] = useState(() => readPreference('theora.sidebar.grouped') === 'true')
  const [closed, setClosed] = useState<Record<string, boolean>>({})
  function togglePin(id: string) {
    const next = new Set(pins)
    if (!next.delete(id)) next.add(id)
    setPins(next)
    savePreference('theora.pinned', JSON.stringify([...next]))
  }
  function toggleGroups() {
    setGrouped(!grouped)
    savePreference('theora.sidebar.grouped', String(!grouped))
  }
  const scoped = project ? tasks.filter(t => t.repo === project) : tasks
  // The same link the conversation's own Task list uses, so a Task for another project still sits under the conversation that registered it.
  const rows = props.conversations.filter(c => !c.archived).map(c => ({c, kids: tasks.filter(t => t.origin_conversation === c.id || t.id === c.task).sort((a,b) => taskNumber(a) - taskNumber(b))}))
  const held = new Set(rows.flatMap(r => r.kids.map(t => t.id)))
  const alone = scoped.filter(t => !held.has(t.id))
  const live = alone.filter(t => !t.archived)
  const landed = live.filter(t => t.display_status === 'stopped' && t.end_reason === 'passed')
    .sort((a,b) => (b.ended_at || '').localeCompare(a.ended_at || '')).slice(0, 5)
  const loose = [...live.filter(isStopped), ...live.filter(isRunning), ...live.filter(isWaiting), ...landed, ...alone.filter(t => t.archived)]
  // Conversations started without a project group together, whatever folder each has.
  const groupOf = (c: Conversation) => c.playground ? '' : c.repo
  const canGroup = !project && new Set(rows.map(r => groupOf(r.c))).size > 1
  const attention = rows.filter(({c,kids}) => c.unread || c.status === 'asking' || c.status === 'error' || kids.some(isStopped))
  const shown = filter === 'attention' ? attention : filter === 'active' ? rows.filter(({c,kids}) => activeChat(c) || kids.some(isRunning)) :
    rows.filter(({c,kids}, i) => i < 20 || pins.has(c.id) || c.id === props.conversation || kids.some(needsLook))
  const pinned = shown.filter(r => pins.has(r.c.id))
  const regular = shown.filter(r => !pins.has(r.c.id))
  const groups = new Map<string, typeof rows>()
  if (grouped && canGroup) for (const row of regular) {
    const repo = groupOf(row.c)
    if (!groups.has(repo)) groups.set(repo, [])
    groups.get(repo)!.push(row)
  }
  const actions = project && <ProjectTaskActions key={project} tasks={scoped}/>
  // One row is selected: the page the main area shows. A Task opened inside its conversation sits in the panel, so the conversation's row stands for both.
  const page = shown.some(r => r.c.id === props.conversation) ? '' : current
  const idWidth = tasks.reduce((width, t) => Math.max(width, t.id.length), 3)
  function row({c, kids}: typeof rows[number]) {
    const name = c.title || c.id
    const open = folds[c.id] ?? (props.conversation === c.id || kids.some(needsLook))
    // A folded conversation with nothing of its own to say shows what its Tasks are doing.
    const [dot, label] = conversationState(c, !open && kids.some(isStopped), open ? [] : kids.filter(isRunning))
    return <Fragment key={c.id}>
      <ConversationRow c={c} current={props.conversation === c.id} dot={dot} label={label} navigate={navigate} archive={props.archive}
        pinned={pins.has(c.id)} togglePin={() => togglePin(c.id)}>
        {kids.length > 0 && <button className="fold" aria-expanded={open} aria-label={name + ' Task ' + (open ? '접기' : '펴기')}
          onClick={() => setFolds({...folds, [c.id]: !open})}><Icon name={open ? 'down' : 'chev'}/></button>}
      </ConversationRow>
      {open && kids.map(t => <TaskRow key={t.id} task={t} current={page} sub open={() => navigate(taskPath(t.id,c.id))}/>)}
    </Fragment>
  }
  return <nav className="side" aria-label="옆 막대">
    <div className="proj">{props.collapse && <IconButton name="side" label="옆 막대 접기" onClick={props.collapse} />}
      <label className="pick"><select aria-label="프로젝트 고르기" value={project} onChange={e => props.selectProject(e.target.value)}>
        <option value="">전체</option>{props.projects.map(p => <option key={p.repo} value={p.repo}>{p.name}</option>)}
      </select></label>
      {canGroup && <IconButton name="folders" label="프로젝트별 묶기" aria-pressed={grouped} onClick={toggleGroups}/>}
    </div>
    <button className={'srow big ' + (!current && !props.conversation && !props.inbox ? 'cur' : '')} onClick={() => navigate('/')}><Icon name="newc"/><span className="t">새 대화</span></button>
    {props.find && <button className="srow" onClick={props.find}><Icon name="search"/><span className="t">찾기</span><kbd className="kbd">Ctrl K</kbd></button>}
    <button className={'srow ' + (props.inbox ? 'cur' : '')} onClick={() => navigate('/inbox')}><Icon name="inbox"/><span className="t">받은편지함</span>{props.unread > 0 && <span className="cnt">{props.unread}</span>}</button>
    <div className="chat-filters" role="group" aria-label="대화 거르기">
      {(Object.keys(filters) as (keyof typeof filters)[]).map(key => <button key={key} className={'fchip' + (filter === key ? ' cur' : '')}
        aria-pressed={filter === key} onClick={() => setFilter(key)}>{filters[key]}
        {key === 'attention' && attention.length > 0 && <span className="n">{attention.length}</span>}</button>)}
    </div>
    <div className="task-scroll" style={{'--task-id-width': idWidth + 'ch'} as CSSProperties}>
      {/* Keep project actions mounted on the first title as conversations and Tasks move. */}
      {(loose.length > 0 || shown.length > 0 || !!actions) && <div className="shead section">{loose.length ? '대화 없는 Task' : pinned.length ? '고정됨' : '대화'}{actions}</div>}
      {loose.map(t => <TaskRow key={t.id} task={t} current={page} open={() => navigate(taskPath(t.id))}/>)}
      {loose.length > 0 && pinned.length > 0 && <div className="shead section">고정됨</div>}
      {pinned.map(row)}
      {(loose.length > 0 || pinned.length > 0) && regular.length > 0 && <div className="shead section">대화</div>}
      {groups.size ? [...groups].map(([repo, list]) => <Fragment key={repo}>
        <button className="project-fold" aria-expanded={!closed[repo]} title={repo} onClick={() => setClosed({...closed, [repo]: !closed[repo]})}>
          <Icon name={closed[repo] ? 'chev' : 'down'}/><span>{props.projects.find(p => p.repo === repo)?.name || repo.split(/[\\/]/).pop() || '플레이그라운드'}</span>
        </button>
        {!closed[repo] && list.map(row)}
      </Fragment>) : regular.map(row)}
      {!shown.length && filter !== 'all' && <p className="dim" role="status">조건에 맞는 대화가 없습니다</p>}
    </div>
    <div className="sfoot"><QuotaMenu accounts={props.accounts} providers={props.providers} navigate={navigate}/></div>
  </nav>
}
