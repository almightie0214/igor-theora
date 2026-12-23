import type { GrantRequest } from './conversation'
import { GrantAccess } from './Sandbox'
import { lazy, Suspense, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import { createRoot } from 'react-dom/client'
import { InternationalizationProvider } from '@astryxdesign/core/i18n'
import koKR from '@astryxdesign/core/locales/ko-KR.generated.js'
import { Theme } from '@astryxdesign/core/theme'
import '@astryxdesign/core/reset.css'
import '@astryxdesign/core/astryx.css'
import '@astryxdesign/theme-neutral/theme.css'
import './console.css'
import './layout.css'
import './settings-layout.css'
import './conversation.css'
import './steps.css'
import './markdown.css'
import { act, listenKeys, tip, Under, useActions } from './actions'
import { Busy, listed, listItems, queueOf, Standing, type Attentions } from './attention'
import { pageDragType } from './Attachments'
import type { Conversation } from './conversation'
import { keepUnder, readRoute, readUnder, screenKey, type Section } from './route'
import { loginNotice, onLoginRequired, type AccountList, type Project, type Task, conversationEndpoint, conversationPath, panelPath, request, taskPath, taskEndpoint } from './api'
import { theme } from './theme'
import { Tips } from './Tips'
import { Toast, toast, toastFailure } from './Toast'
import { ring } from './sound'
import { connectEvents, type ChatHooks } from './events'
import { Side, type Around, type Kept, type Stance } from './Side'
import { Sidebar } from './Sidebar'
import { ErrorBand } from './Panel'
import { PermissionSettings } from './PermissionSettings'
import { ModelSettings } from './ModelSettings'
import { Accounts } from './Accounts'
import { Usage } from './Usage'
import { DesktopStatus, useDesktop } from './Desktop'
import { NextButton, TitleBar } from './TitleBar'
import { GeneralSettings } from './GeneralSettings'
import { PreferencesContext, useSavedPreferences } from './preferences'
import { draftOf, hasWords, type Unsent } from './draft'
import { useNewDraft } from './useNewDraft'
import { SettingsModal } from './Settings'
import { McpSettings } from './McpSettings'
import { SkillSettings } from './SkillSettings'
import { NotifySettings } from './NotifySettings'
import { Overview } from './Overview'
import { Archive } from './Archive'
import { Rename, Rows, useRows } from './rows'
import { TokenUsage } from './TokenUsage'
import { IconButton } from './icons'
import { readPreference, savePreference } from './layout'
import { useColumns, useViewWidth } from './useColumns'
import { useRead } from './useRead'
import { useSeen } from './useSeen'
import { locale, say } from './text'
import type { Finding } from './ChatFind'
import type { FindKind } from './Find'
import type { HelpTab } from './Help'

const Find = lazy(() => import('./Find'))
const Help = lazy(() => import('./Help'))
const Projects = lazy(() => import('./Projects'))

// Goes round the parts of the screen in sight and gives the focus to where a person would start in each.
function moveArea(by: number) {
  const areas = [...document.querySelectorAll<HTMLElement>('.side, .chat, .cbox textarea, .panel')].filter(a => !a.closest('[inert]'))
  const at = areas.findIndex(a => a.contains(document.activeElement))
  const area = areas[((at < 0 && by < 0 ? 0 : at) + by + areas.length) % areas.length]
  const first = area?.matches('.side, .panel') && (area.querySelector<HTMLElement>('.term textarea, [aria-current=page]') || area.querySelector<HTMLElement>('button, input, textarea, select'))
  ;(first || area)?.focus({preventScroll: true})
}

function onVisibility(update: () => void) {
  document.addEventListener('visibilitychange', update)
  return () => document.removeEventListener('visibilitychange', update)
}

const nothing: Kept = {files: [], visuals: []}

function App({desktop}: {desktop: boolean}) {
  const [route, setRoute] = useState(() => readRoute())
  const settingsPage = route.settings
  // Settings open over the screen shown last, here or on the next visit.
  useEffect(() => { if (route.screen) savePreference(screenKey, route.screen) }, [route.screen])
  const [project, setProject] = useState('')
  // The folder a new conversation starts in: the last chosen, an empty string for no project, or none chosen yet.
  const [draftRepo,setDraftRepo] = useState(() => readPreference('theora.project'))
  function chooseRepo(repo:string) {setDraftRepo(repo); savePreference('theora.project',repo)}
  const viewWidth = useViewWidth(), phone = viewWidth < 760
  const visible = useSyncExternalStore(onVisibility, () => !document.hidden)
  // The window over the screen: a kind of finding, or a part of the help.
  const [over, setOver] = useState<'' | 'projects' | FindKind | HelpTab>('')
  const [resetVersion, setResetVersion] = useState(0)
  const [archiveVersion, setArchiveVersion] = useState(0)
  const [settingsVersion, setSettingsVersion] = useState(0)
  const preferences = useSavedPreferences(settingsVersion)
  const mode = preferences.theme
  const [version, setVersion] = useState(0)
  const [detailVersion, setDetailVersion] = useState(0)
  const [disconnected, setDisconnected] = useState(false)
  // What every conversation and Task shows, as the server tells it.
  const [attention, setAttention] = useState<Attentions>({})
  const [listVersion,setListVersion] = useState(0)
  // How many of the latest the lists show, and the row that is open in the overview.
  const [listing,setListing] = useState(20)
  const [peek,setPeek] = useState('')
  const [finding, setFinding] = useState<Finding>()
  const [jump, setJump] = useState(0)
  const unsent = useRead<Unsent[]>('/api/unsent', listVersion)
  const conv = route.conversation
  useLayoutEffect(() => setFinding(was => was?.chat === conv ? was : undefined), [conv])
  const openTask = route.panel !== false ? route.id : ''
  const currentTask = useRef(openTask)
  useLayoutEffect(() => { currentTask.current = openTask }, [openTask])
  const watched = useRef<{id: string; hooks: ChatHooks} | undefined>(undefined)
  const [watch] = useState(() => (id: string, hooks: ChatHooks) => {
    watched.current = {id, hooks}
    return () => { if (watched.current?.hooks === hooks) watched.current = undefined }
  })
  const refresh = () => setVersion(v => v + 1)
  const refreshDetail = () => setDetailVersion(v => v + 1)
  const refreshArchives = () => {
    refresh()
    setListVersion(v => v+1)
    setArchiveVersion(v => v+1)
  }
  const refreshAll = () => {refresh(); refreshDetail(); setListVersion(v=>v+1)}
  useEffect(() => connectEvents({
    currentTask: () => currentTask.current,
    currentConversation: () => watched.current?.id || '',
    conversations: affected => {setListVersion(v => v+1); if (affected.has(watched.current?.id ?? '')) watched.current?.hooks.reread()},
    commandOutput: line => watched.current?.hooks.commandOutput(line),
    stream: delta => watched.current?.hooks.stream(delta),
    refreshState: refresh,
    attention: (items, whole) => setAttention(last => Object.fromEntries(Object.entries({...whole ? {} : last, ...items}).filter(([, at]) => at)) as Attentions),
    sound: ring,
    agents: (tasks, background) => watched.current?.hooks.agents(tasks, background),
    terminals: () => watched.current?.hooks.terminals(),
    settings: () => {refreshArchives(); setSettingsVersion(v => v + 1); watched.current?.hooks.reread(); refreshDetail()},
    refreshDetail,
    reset: () => { setResetVersion(v => v + 1); refreshAll(); watched.current?.hooks.reread() },
    connection: state => {if (state !== 'open') watched.current?.hooks.broken(); setDisconnected(state === 'error')},
  }), [])
  useEffect(listenKeys, [])
  useLayoutEffect(() => {
    const media = matchMedia('(prefers-color-scheme: dark)')
    const update = () => {
      const dark = mode === 'dark' || (mode === 'system' && media.matches)
      document.documentElement.classList.toggle('dark', dark)
      document.documentElement.classList.toggle('light', !dark)
    }
    update()
    media.addEventListener('change', update)
    return () => media.removeEventListener('change', update)
  }, [mode])
  const tasks = useRead<Task[]>('/api/tasks', version)
  const allTasks = tasks?.data || []
  const conversations = useRead<Conversation[]>('/api/conversations',listVersion)
  const convList = conversations?.data || []
  const repos = [...new Set([...allTasks.map(t => t.repo), ...convList.map(c => c.repo)])].sort()
  const projects = useRead<Project[]>('/api/projects', JSON.stringify([resetVersion, repos]))
  const accounts = useRead<AccountList>('/api/accounts', version)
  const health = useRead<{cleaning: boolean; cleanup_error?: string; port_error?: string; notification_error?: string; grants?: GrantRequest[]}>('/api/health', resetVersion+archiveVersion)
  const chat = convList.find(c => c.id === conv), task = allTasks.find(t => t.id === route.id)
  const scoped = project ? allTasks.filter(t => t.repo === project) : allTasks
  const appErrors = useDesktop()?.errors
  // Errors of the app that were settled and can still be brought back.
  const [settledErrors, setSettledErrors] = useState<string[]>([])
  const items = useMemo(() => listItems(convList, allTasks, appErrors || [], attention).filter(i => !settledErrors.includes(i.id)), [conversations?.data, tasks?.data, appErrors, attention, settledErrors])
  const scopedItems = project ? items.filter(i => i.repo === project) : items
  const unread = scopedItems.filter(i => i.at.state === 'wait').length
  // Every project counts here: a browser tab stands for the whole console.
  useEffect(() => {
    const count = items.filter(i => i.at.state === 'wait').length
    document.title = [items.some(i => i.at.state === 'work') && '●', count > 0 && '(' + count + ')', 'Theora'].filter(Boolean).join(' ')
  }, [items])
  const [stance, setStance] = useState<Stance>({panel: false})
  const {panel: panelOpen, waiting} = stance, cardOpen = !!stance.card
  // Cards the person moved away from. In memory only and never pruned: a handful of short ids per page session.
  const [dismissed, setDismissed] = useState(() => new Set<string>())
  // Every route change by the person passes here: moving to any entry that does not open the waiting card dismisses it,
  // whether or not the card has content to show at that moment.
  function applyRoute() {
    const next = readRoute()
    if (waiting && next.card !== waiting) setDismissed(prev => new Set(prev).add(waiting))
    if (!next.now) setPeek('')
    setRoute(next); columns.setDrawer(false)
  }
  useEffect(() => {
    function pop() { applyRoute(); setOver('') }
    window.addEventListener('popstate', pop)
    return () => window.removeEventListener('popstate', pop)
  }, [waiting])
  function navigate(path: string, state: {panel?:boolean; card?:string} = {}, replace = false) {
    const previous = history.state
    if (location.pathname + location.search + location.hash !== path || previous?.panel !== state.panel || previous?.card !== state.card)
      history[replace ? 'replaceState' : 'pushState'](state,'',path)
    applyRoute()
  }
  /** Changes the address of the screen in its place, also when settings or the overview lie over it. */
  function readdress(path: string) {
    const over = readRoute()
    if (over.settings) savePreference(screenKey, path)
    else if (over.now) keepUnder({path, state:{}})
    else return navigate(path, history.state ?? {}, true)
    applyRoute()
  }
  /** Changes the address without the person having asked for it. */
  const settle = (path: string) => { history.replaceState(history.state, '', path); setRoute(readRoute()) }
  // The overview lies over the screen that is open, which comes back as it was when the overview is closed.
  const before = useRef<Element | null>(null)
  function toggleNow() {
    if (route.now && phone && columns.drawer) return columns.setDrawer(false)
    if (!route.now) {
      before.current = document.activeElement
      keepUnder({path:location.pathname + location.search + location.hash, state:{panel:route.panel, card:stance.card ?? route.card}})
      return navigate('/now')
    }
    const {path, state} = readUnder()
    navigate(path, state)
    requestAnimationFrame(() => (before.current as HTMLElement | null)?.focus({preventScroll:true}))
  }
  const starting = !conv && !route.id && !route.archive
  const fresh = useNewDraft(starting ? route.start : 0, conv ? '' : route.id, starting, readdress)
  /** Opens an empty box for a new conversation. */
  async function openNew(repo?: string) {
    const next = await fresh.empty(repo)
    navigate('/')
    if (!matchMedia('(pointer: coarse)').matches) requestAnimationFrame(() => act('box'))
    return next
  }
  /** Files dropped on a row wait in that conversation's box, or with an empty id in one for a new conversation. */
  async function attachTo(id: string, files: File[]) {
    if (id) navigate(conversationPath(id))
    ;(id ? draftOf(id) : await openNew()).take(files)
  }
  const draft = conv ? draftOf(conv) : fresh.draft
  // Files and drawings opened from a conversation, while this tab lives.
  const [kept, setKept] = useState<Record<string,Kept>>({})
  // A Task shows beside the conversation it came from, as long as that one is not archived.
  useEffect(() => {
    const origin = route.screen && !route.now && !conv && convList.find(c => c.id === task?.origin_conversation)
    if (origin && !origin.archived) settle(conversationPath(origin.id)+location.pathname+location.search+location.hash)
  },[task,route,conversations?.data])
  const columns = useColumns(viewWidth, phone, panelOpen)
  const [seenError,setSeenError] = useState('')
  useSeen(visible && route.now ? [peek] : [], attention, setSeenError)
  const {drawer, sideVisible, openSidebar, collapse} = columns
  const toggle = (next: 'projects' | FindKind | HelpTab) => { columns.setDrawer(false); setOver(v => v === next ? '' : next) }
  const find = () => toggle('all')
  function selectProject(repo: string) {
    setOver(''); setProject(repo)
    if (repo) chooseRepo(repo)
    if (!repo || route.now || route.archive) return
    if (!starting) { if (repo !== (chat?.repo || task?.repo)) navigate('/') }
    else if (!hasWords(draft.read().words)) draft.choose({repo})
  }
  const connectionError = disconnected ? say('다시 연결 중… (놓친 사건만 받음)') : ''
  const error = tasks?.error || projects?.error || accounts?.error || conversations?.error || unsent?.error || seenError || preferences.error
  const newRepo = project || (draftRepo ?? projects?.data?.[0]?.repo ?? '')
  const repo = chat?.repo || task?.repo || (fresh.start.repo ?? newRepo)
  const selectRepo = (chosen: string) => {chooseRepo(chosen); if (project) setProject(chosen)}
  const repoName = chat?.playground ? say('플레이그라운드') : projects?.data?.find(p => p.repo === repo)?.name || repo.split(/[\\/]/).pop()
  /** Leaves the screen that shows one of these, also under the overview. Returns the way back. */
  function leave(ids: string[]) {
    const current = readRoute(), here = current.now ? readUnder().path : location.pathname + location.search
    if (!ids.includes(current.conversation) && !ids.includes(current.id)) return () => {}
    const show = (path: string) => readRoute().now ? readdress(path) : navigate(path)
    show('/')
    return () => show(here)
  }
  async function archive(kind: 'task' | 'conversation', id: string) {
    const endpoint = kind === 'task' ? taskEndpoint(id) : conversationEndpoint(id)
    await request(endpoint + '/archive', {})
    const back = leave([id])
    refreshArchives()
    toast(kind === 'task' ? say('{id} Task를 보관했습니다', {id}) : say('‘{name}’ 대화를 보관했습니다', {name: convList.find(c => c.id === id)?.title || id}), async () => {
      // Opening an archived one brings it back.
      await request(endpoint)
      refreshArchives()
      back()
    })
  }
  const rows = useRows({items, desktop, shown: route.now ? [] : [conv, openTask], fold: ids => { if (ids.includes(peek)) setPeek('') }, navigate, leave, refresh: refreshArchives,
    archive: id => archive('conversation', id), hideErrors: (ids, hide) => setSettledErrors(now => hide ? [...now, ...ids] : now.filter(id => !ids.includes(id)))})
  const queue = queueOf(scopedItems).filter(i => route.now || i.id !== (conv || openTask))
  function next() {
    const to = queue[0]
    if (to) navigate(to.chat ? conversationPath(to.id) : taskPath(to.id))
    else toast(say('확인할 대화가 없습니다'))
  }
  function answered() {
    const to = preferences.after_answer === 'next' && queue.find(i => i.chat)
    if (to) navigate(conversationPath(to.id))
  }
  const togglePanel = !route.now && (conv || route.id || panelOpen) ? () => act('panel') : undefined
  useActions({
    find, findAction: () => toggle('actions'), stars: () => toggle('stars'), findFile: !!chat && !route.now && (() => toggle('files')),
    project: () => toggle('projects'),
    newChat: () => void openNew(), now: toggleNow,
    next,
    prevArea: () => moveArea(-1), nextArea: () => moveArea(1),
    side: sideVisible ? collapse : openSidebar,
    archived: () => navigate('/archive'), settings: () => navigate('/settings/general'), notices: () => navigate('/settings/notify'), keys: () => toggle('keys'), guide: () => toggle('guide'),
  })
  // A question for the assistant goes in the message box, after what is there; the person sends it.
  function ask(question: string, about: File) {
    if (route.now) toggleNow()
    draft.add(question, about)
    setOver('')
    requestAnimationFrame(() => act('box'))
  }
  /** Opens a conversation at a message. With words it opens the search of the conversation at them. */
  function openAt(id: string, event: number, query = '') {
    setFinding(was => query ? {chat: id, query, event, n: (was?.n ?? 0) + 1} : undefined)
    setJump(j => j + 1)
    navigate(conversationPath(id) + (query ? '' : '#item-' + event))
  }
  const around: Around = {desktop, phone, drawer, visible, now: route.now, items, conversations: convList, tasks: allTasks, projects: projects?.data || [], accounts: accounts?.data, attention,
    listed: !!conversations?.data && !!projects?.data, version, listVersion, detailVersion, connectionError, rows, watch, refresh: refreshAll, seenError: setSeenError, archive, answered}
  const [slot, setSlot] = useState<HTMLElement | null>(null)
  const cardClose = useRef<HTMLButtonElement>(null), opener = useRef<HTMLElement>(null)
  // A phone sheet makes the conversation inert: while the card sheet is open focus is in it, and when it closes focus
  // returns to the button that opened it. Leaving phone width forgets that button.
  useLayoutEffect(() => {
    if (!phone) opener.current = null
    else if (cardOpen) cardClose.current?.focus()
    else opener.current?.focus()
  }, [cardOpen, phone])
  const title = chat?.title
  const standing = route.now ? undefined : attention[conv || route.id]
  const renaming = rows.value.renaming?.place === 'title' && rows.value.renaming.id === conv && <Rename id={conv} title={title || ''} place="title"/>
  const titleTask = !conv || phone && panelOpen && !cardOpen ? task : undefined
  const chatTitle = route.archive ? say('보관함') : title || conv || (route.id ? route.id+' '+(task?.title || '') : say('새 대화'))
  const taskCount = items.find(i => i.id === conv)?.kids.length || 0
  const sideButton = !desktop && !sideVisible && <IconButton name="side" label={say('옆 막대 열기')} title={tip(say('옆 막대 열기'), 'side')} onClick={openSidebar}/>
  const notices = <>
    <DesktopStatus/>
    {health?.data?.port_error && <ErrorBand stage={say('콘솔 포트')} text={health.data.port_error}/>}
    {health?.data?.notification_error && <ErrorBand stage={say('상태 갱신')} text={health.data.notification_error}/>}
  </>
  const errors = <>
    {health?.data?.cleanup_error && <div><ErrorBand stage={say('자료 정리')} text={health.data.cleanup_error}/>{health.data.grants?.map(g => <div key={g.ticket} className="cleanup-grant source-text"><code>{g.path}</code><GrantAccess {...g}/></div>)}</div>}
    {error && <div className="banner err" role="alert">{error}</div>}
  </>
  return <InternationalizationProvider locale={locale} messages={{'ko-KR': koKR}}><Theme theme={theme} mode={mode}><PreferencesContext value={preferences}><Rows value={rows.value}>
    {desktop && <TitleBar controls={{
      sideVisible, toggleSide:sideVisible ? collapse : openSidebar, find,
      panelOpen, togglePanel,
      panelButton:cardClose, title:route.now ? say('현황') : route.archive ? say('보관함') : titleTask?.title ?? title, rename:renaming, standing, waiting:queue.length, next,
    }}/>}
    <div className={['frame', panelOpen ? '' : 'closed', sideVisible ? '' : 'side-hidden', route.now ? 'covered' : '', columns.overlay ? 'overlay-side' : '', columns.dragging ? 'dragging' : ''].join(' ')}
      style={columns.style}
      onDragStart={e => e.dataTransfer.setData(pageDragType, '')}>
      {drawer && <div className="drawer-shade" onClick={collapse}/>}
      <div className="side-wrap" inert={!sideVisible}>
        <Sidebar items={scopedItems} all={items} live={attention} conversation={route.now ? '' : conv} now={route.now} archive={!route.now && route.archive} picks={rows.value.picks.picking && (!route.now || drawer)} listing={listing} more={() => setListing(listing + 20)} project={project} projects={projects?.data || []}
          accounts={accounts?.data?.accounts || []} providers={accounts?.data?.providers || []} current={route.now ? '' : route.id} unread={unread}
          start={repo => { if (repo !== undefined) chooseRepo(repo); void openNew(repo) }} unsent={unsent?.data ?? []} written={starting && !route.now ? route.start : -1} attach={(id, files) => void attachTo(id, files)} navigate={navigate} collapse={desktop ? undefined : collapse} find={desktop ? undefined : find} />
      </div>
      {sideVisible && !columns.overlay && <div {...columns.sideGrip}/>}
      <main className="mid" inert={drawer || route.now || phone && panelOpen}>
        {/* The app's title bar says everything this row would over the archive. */}
        {!(desktop && !phone && route.archive) && <header className={phone ? 'ptop' : 'head'}>{sideButton}
          {(!phone || desktop) && repoName && !route.archive && <span className="crumb">{repoName}</span>}
          {!desktop && renaming || <h1 className={desktop && (route.archive || (titleTask ?? chat)?.title) ? 'visually-hidden' : 'ttl'}>{chatTitle}</h1>}
          {!desktop && !phone && <Standing at={standing}/>}
          {health?.data?.cleaning && <span className="cleaning" role="status"><Busy/>{say('샌드박스 정리 중')}</span>}
          <div className="meta">{chat && !phone && <>{taskCount > 0 && <span>{say('Task {n}개', {n: taskCount})}</span>}<TokenUsage usage={chat.usage}/></>}
            {(!desktop || phone) && <NextButton waiting={queue.length} next={next}/>}
            {!desktop && phone && <IconButton name="search" label={say('찾기')} title={tip(say('찾기'), 'find')} onClick={find}/>}
            {!desktop && !route.archive && (phone || route.id || conv) && <IconButton name={panelOpen ? 'panelOn' : 'panel'} label={panelOpen ? say('패널 닫기') : say('패널 열기')} title={tip(panelOpen ? say('패널 닫기') : say('패널 열기'), 'panel')} aria-expanded={panelOpen} onClick={() => act('panel')}/>}</div>
        </header>}
        {!(phone && panelOpen) && notices}
        {errors}
        {route.archive ? <section className="main on"><Archive project={project} projects={projects?.data || []} version={resetVersion+archiveVersion} navigate={navigate} refresh={refreshArchives}/></section>
          : <Under value={route.now}><Side key={conv || route.id || draft.key} around={around} route={route} draft={draft} repo={fresh.start.repo ?? newRepo} selectRepo={selectRepo}
            kept={kept[conv] ?? nothing} keep={change => setKept(now => ({...now, [conv]: {...now[conv] ?? nothing, ...change}}))} dismissed={dismissed}
            finding={finding?.chat === conv ? finding : undefined} setFinding={setFinding} jump={jump} jumpAgain={() => setJump(j => j + 1)}
            slot={slot} cardClose={cardClose} opener={opener} navigate={navigate} settle={settle} tell={(stance = {panel: false}) => setStance(stance)}/></Under>}
      </main>
      <aside className={phone ? 'panel sheet' : 'panel'} aria-label={say('패널')} inert={!panelOpen || drawer || route.now}>
        <div className="grab"/>
        {phone && panelOpen && notices}
        {panelOpen && !phone && <div {...columns.panelGrip}/>}
        <div className="panel-slot" ref={setSlot}/>
      </aside>
      {route.now && <Overview items={listed(scopedItems, listing).filter(i => !i.at.until)} live={attention} open={peek} setOpen={setPeek} inert={drawer} projects={projects?.data || []} repo={newRepo} selectRepo={selectRepo} write={async text => { (await openNew()).add(text) }}
        settle={list => void rows.settleAll(list).catch(toastFailure)} archive={list => void rows.archiveAll(list).catch(toastFailure)}
        accounts={accounts?.data} version={version} navigate={navigate} refresh={refreshAll}>
        {!desktop && (phone || !sideVisible) && <header className={phone ? 'ptop' : 'head'}>{sideButton}<h1 className="ttl">{say('현황')}</h1></header>}
        {notices}
        {errors}
      </Overview>}
      {settingsPage && <SettingsModal section={settingsPage} choose={(s: Section) => navigate('/settings/'+s)} close={() => navigate(readPreference(screenKey) || '/')}>
        {settingsPage === 'accounts' ? <Accounts version={version} data={accounts?.data} error={accounts?.error} refresh={refresh}/> :
          settingsPage === 'models' ? <ModelSettings version={version} accounts={accounts?.data} refresh={refresh}/> :
          settingsPage === 'tokens' ? <Usage project={project} version={version+listVersion} providers={accounts?.data?.providers || []} accounts={accounts?.data?.accounts || []}/> :
          settingsPage === 'permissions' ? <PermissionSettings projects={projects?.data || []}/> :
          settingsPage === 'mcp' ? <McpSettings version={settingsVersion}/> :
          settingsPage === 'skills' ? <SkillSettings version={settingsVersion}/> :
          settingsPage === 'notify' ? <NotifySettings/> :
          <GeneralSettings version={resetVersion+archiveVersion} refresh={refreshArchives}/>}
      </SettingsModal>}
      {over && <Suspense fallback={null}>{over === 'keys' || over === 'guide' ? <Help tab={over} choose={setOver} ask={ask} close={() => setOver('')}/> :
        over === 'projects' ? <Projects projects={projects?.data || []} chosen={project} none={{name: say('모든 프로젝트'), icon: 'folders'}} pick={selectProject} close={() => setOver('')}/> :
        <Find start={over} conversations={convList} live={attention} here={chat?.playground ? '' : repo} openAt={openAt} tasks={scoped} projects={projects?.data || []} repo={chat?.repo || ''} openFile={path => navigate(panelPath(conv, 'file', {path}))} close={() => setOver('')} navigate={navigate}/>}</Suspense>}
      <Tips/>
      {rows.over}
    </div>
    <Toast/>
  </Rows></PreferencesContext></Theme></InternationalizationProvider>
}
// Only the main window's login carries this fragment. Keep it in that top-level
// browsing context across reloads, never in shared storage or subsequent links.
const consoleWindow = 'theora-console'
if (window === window.top && window.chrome?.webview && location.hash === '#' + consoleWindow) {
  window.name = consoleWindow
  history.replaceState(history.state, '', location.pathname + location.search)
}

function Console() {
  const loginMessage = useSyncExternalStore(onLoginRequired, loginNotice)
  const desktop = !!useDesktop() || (window === window.top && window.name === consoleWindow && !!window.chrome?.webview)
  if (loginMessage) return <>{desktop && <TitleBar/>}<main className="login-required"><div className="banner" role="alert"><b>{say('연결')}</b><span>{loginMessage}</span></div></main></>
  return <App desktop={desktop}/>
}
createRoot(document.getElementById('root')!).render(<Console/>)
