import type { GrantRequest } from './conversation'
import { GrantAccess } from './Sandbox'
import { lazy, memo, Suspense, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore, type ReactNode } from 'react'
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
import { Chat, type CardContent, type VisualActions } from './Chat'
import { ChatError } from './ChatError'
import { pageDragType } from './Attachments'
import { Composer } from './Composer'
import { Todos } from './Todos'
import { conversationViews, fileChoice, PanelQuick, taskChoice, viewChoice, visualChoice, ViewPicker, type PanelChoice } from './ViewPicker'
import { Canvas } from './Canvas'
import { VisualView, type Visual } from './Render'
import { FileView } from './FileView'
import { AgentPanel } from './Agents'
// The terminal brings xterm, so it loads when it first shows.
const TerminalView = lazy(() => import('./Terminal').then(m => ({default: m.TerminalView})))
import { ConversationChanges } from './Changes'
import { commentKey, type PanelComment } from './Code'
import { type Conversation, type View } from './conversation'
import { keepUnder, readRoute, readUnder, screenKey, type Section } from './route'
import { errorText, loginNotice, onLoginRequired, type AccountList, type Project, type Task, conversationEndpoint, conversationPath, panelPath, request, taskPath, isRunning, taskEndpoint } from './api'
import { theme } from './theme'
import { Tips } from './Tips'
import { Toast, toast, toastFailure } from './Toast'
import { ring } from './sound'
import { Loading, LoadingChat } from './Loading'
import { connectEvents, streamParts, type StreamPart } from './events'
import { Sidebar } from './Sidebar'
import { Panel, ErrorBand } from './Panel'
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
import { rowOf } from './RowMenu'
import { canWait, Rename, Rows, useRows } from './rows'
import { TokenUsage } from './TokenUsage'
import type { Detail } from './detail'
import { IconButton } from './icons'
import { readPreference, savePreference } from './layout'
import { useColumns, useViewWidth } from './useColumns'
import { useRead } from './useRead'
import { locale, say } from './text'
import type { Finding } from './ChatFind'
import { saveChat } from './exportChat'
import type { FindKind } from './Find'
import type { HelpTab } from './Help'

const Find = lazy(() => import('./Find'))
const Help = lazy(() => import('./Help'))
const Projects = lazy(() => import('./Projects'))
// While the panel slides shut it keeps showing what it showed when it was last open.
const Keep = memo(({children}: {open: boolean; children: ReactNode}) => children, (_, next) => !next.open)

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
  const [chatVersion,setChatVersion] = useState(0)
  const [finding, setFinding] = useState<Finding>()
  const refreshChat = () => setChatVersion(v => v+1)
  const currentChat = useRef(route.conversation)
  const unsent = useRead<Unsent[]>('/api/unsent', listVersion)
  const revision = useRef(0)
  const outputRevision = useRef(0)
  const [commandOutput,setCommandOutput] = useState('')
  const recoverStream = useRef(true)
  const recoveryTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const [live,setLive] = useState<{id:string; parts:StreamPart[]}>({id:'',parts:[]})
  useLayoutEffect(() => {currentChat.current=route.conversation; revision.current++; setCommandOutput(''); recoverStream.current=true; clearTimeout(recoveryTimer.current); setLive({id:route.conversation,parts:[]}); setFinding(was => was?.chat === route.conversation ? was : undefined)},[route.conversation])
  const readChat = useCallback(async (path:string, body?:unknown, signal?:AbortSignal) => {
    const stamp = revision.current, outputStamp = outputRevision.current
    const data = await request<View>(path,body,signal)
    if (!signal?.aborted && currentChat.current === data.id && outputStamp === outputRevision.current) setCommandOutput(data.command?.last ?? '')
    if (!signal?.aborted && currentChat.current === data.id) {
      if (stamp === revision.current) { setLive({id:data.id,parts:data.stream}); recoverStream.current=false }
      // The words went on meanwhile. What had ended before the question is in the answer.
      else setLive(prev => ({...prev,parts:prev.parts.filter(p => p.ended === undefined || p.ended > stamp)}))
    }
    return data
  },[])
  const chat = useRead<View>(route.conversation ? conversationEndpoint(route.conversation) : '',chatVersion,readChat,true)
  const view = chat?.error ? undefined : chat?.data
  const openTask = route.panel !== false ? route.id : ''
  const currentTask = useRef(openTask)
  useLayoutEffect(() => { currentTask.current = openTask }, [openTask])
  // The agent graph reads again only for this conversation's own events and those of its Tasks.
  const [agentsVersion, setAgentsVersion] = useState(0)
  const [terminalsVersion, setTerminalsVersion] = useState(0)
  const [jump, setJump] = useState(0)
  const chatTaskIds = useRef<string[]>([])
  useLayoutEffect(() => { chatTaskIds.current = view?.tasks.map(t => t.id) || [] }, [view])
  const refresh = () => setVersion(v => v + 1)
  const refreshDetail = () => setDetailVersion(v => v + 1)
  const refreshArchives = () => {
    refresh()
    setListVersion(v => v+1)
    setArchiveVersion(v => v+1)
  }
  useEffect(() => connectEvents({
    currentTask: () => currentTask.current,
    currentConversation: () => currentChat.current,
    conversations: affected => {setListVersion(v => v+1); if (affected.has(currentChat.current)) refreshChat()},
    commandOutput: line => {outputRevision.current++; setCommandOutput(line)},
    stream: delta => {
      revision.current++
      if (recoverStream.current) {
        clearTimeout(recoveryTimer.current)
        recoveryTimer.current=setTimeout(refreshChat,120)
      }
      const id = currentChat.current, now = revision.current
      setLive(prev => {
        const parts = prev.id === id ? prev.parts : []
        return {id,parts:delta ? streamParts(parts,delta) : parts.map(p => ({ended:now,...p}))}
      })
    },
    refreshState: refresh,
    attention: (items, whole) => setAttention(last => Object.fromEntries(Object.entries({...whole ? {} : last, ...items}).filter(([, at]) => at)) as Attentions),
    sound: ring,
    agents: (tasks, background) => { if (background) refreshChat(); if (background || chatTaskIds.current.some(id => tasks.has(id))) setAgentsVersion(v => v + 1) },
    terminals: () => setTerminalsVersion(v => v + 1),
    settings: () => {refreshArchives(); setSettingsVersion(v => v + 1); refreshChat(); refreshDetail()},
    refreshDetail,
    reset: () => { setResetVersion(v => v + 1); refresh(); refreshDetail(); refreshChat(); setListVersion(v=>v+1) },
    connection: state => {if (state !== 'open') recoverStream.current=true; setDisconnected(state === 'error')},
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
  const listedState = allTasks.find(t => t.id === openTask)?.display_status
  const detail = useRead<Detail>(openTask ? taskEndpoint(openTask) : '', JSON.stringify([detailVersion, listedState]), undefined, true)
  const lastDetail = useRef<Detail | undefined>(undefined)
  useLayoutEffect(() => { if (detail?.data) lastDetail.current = detail.data }, [detail?.data])
  const panelDetail = detail?.error ? undefined : detail?.data || (lastDetail.current?.summary.id === route.id ? lastDetail.current : undefined)
  const selected = detail?.data?.summary || allTasks.find(t => t.id === route.id)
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
  const chatTasks = view ? view.tasks.map(t => allTasks.find(row => row.id === t.id) || t) : selected ? [selected] : []
  // An archived Task opens only when the person picks it: opening restores it.
  const defaultTask = chatTasks.find(isRunning) || chatTasks.findLast(t => !t.archived)
  const [card, setCard] = useState<CardContent>()
  // Cards the person moved away from. In memory only and never pruned: a handful of short ids per page session.
  const [dismissed, setDismissed] = useState(() => new Set<string>())
  const cardOpen = !!card && (route.card === card.id || !phone && !dismissed.has(card.id))
  const routeOpen = route.panel !== false && (!!route.id || !!route.view || !phone && !!view?.todos.length && !chatTasks.length)
  const panelOpen = cardOpen || routeOpen
  const waiting = view?.pending?.id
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
  // The overview lies over the screen that is open, which comes back as it was when the overview is closed.
  const before = useRef<Element | null>(null)
  function toggleNow() {
    if (route.now && phone && columns.drawer) return columns.setDrawer(false)
    if (!route.now) {
      before.current = document.activeElement
      keepUnder({path:location.pathname + location.search + location.hash, state:{panel:route.panel, card:cardOpen ? card.id : route.card}})
      return navigate('/now')
    }
    const {path, state} = readUnder()
    navigate(path, state)
    requestAnimationFrame(() => (before.current as HTMLElement | null)?.focus({preventScroll:true}))
  }
  const opener = useRef<HTMLElement | null>(null)
  const cardClose = useRef<HTMLButtonElement>(null)
  function openCard(id: string) {
    if (cardOpen && card.id === id) return
    if (phone) opener.current = document.activeElement as HTMLElement
    navigate(location.pathname + location.search + location.hash, {panel:route.panel, card:id})
  }
  // A phone sheet makes the conversation inert: while the card sheet is open focus is in it, and when it closes focus
  // returns to the button that opened it. Leaving phone width forgets that button.
  useLayoutEffect(() => {
    if (!phone) opener.current = null
    else if (cardOpen) cardClose.current?.focus()
    else opener.current?.focus()
  }, [cardOpen, phone])
  const conv = route.conversation
  function chooseTask(id: string) {
    navigate(id ? taskPath(id,conv) : panelPath(conv,'todos'))
  }
  // key: a view name, task:<id> or file:<path>, as ViewPicker gives it.
  function chooseView(key: string) {
    if (key.startsWith('task:')) chooseTask(key.slice(5))
    else if (key.startsWith('visual:')) navigate(panelPath(conv,'visual',{id:key.slice(7)}))
    else if (key.startsWith('file:')) openFile(key.slice(5))
    else navigate(panelPath(conv,key))
  }
  function openFile(path: string, line = 0) { navigate(panelPath(conv,'file',{path,line})) }
  function openComment(c: PanelComment) {
    if (c.canvas) return navigate(panelPath(conv,'canvas',{frame:c.canvas}))
    if (c.turn) navigate(panelPath(conv,'changes',{turn:c.turn === 'all' ? '' : c.turn,path:c.path,line:c.line,old:c.deleted ? 1 : 0}))
    else openFile(c.path,c.line)
  }
  function togglePanel() {
    const id = route.id || defaultTask?.id || ''
    const here = location.pathname + location.search
    // A view closes in place so opening the panel again shows it; a Task closes to the conversation.
    if (panelOpen) navigate(route.view ? here : conv ? conversationPath(conv) : location.pathname, {panel:false})
    else if (route.view) navigate(here, {panel:true})
    else if (!id && card && !view?.todos.length) openCard(card.id)
    else chooseTask(id)
  }
  // Files opened from the chat, per conversation, while this tab lives.
  const [opened, setOpened] = useState<Record<string,string[]>>({})
  useEffect(() => {
    const file = route.view === 'file' && route.file
    if (file) setOpened(prev => prev[conv]?.includes(file) ? prev : {...prev, [conv]: [...prev[conv] || [], file]})
  }, [conv, route.view, route.file])
  // Drawings opened big, per conversation, while this tab lives.
  const [visuals, setVisuals] = useState<Record<string,Visual[]>>({})
  const [canvasError, setCanvasError] = useState('')
  const visualActions: VisualActions = {
    open: v => {
      setVisuals(prev => prev[conv]?.some(o => o.id === v.id) ? prev : {...prev, [conv]: [...prev[conv] || [], v]})
      navigate(panelPath(conv,'visual',{id:v.id}))
    },
    toCanvas: async v => {
      setCanvasError('')
      try { await request(conversationEndpoint(conv)+'/canvas',{visual:v.id}) }
      catch (err) { setCanvasError(errorText(err)); return }
      navigate(panelPath(conv,'canvas',{frame:v.title.trim()}))
    },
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
  // Line comments wait above the composer with the rest of the draft until the next words carry them.
  const draft = conv ? draftOf(conv) : fresh.draft
  const comments = useSyncExternalStore(draft.subscribe, draft.comments)
  const commented = useMemo(() => new Set(comments.map(commentKey)), [comments])
  const addComment = (c: PanelComment) => draft.change({comments: [...comments, c]})
  useEffect(() => {
    if (!route.screen || route.now) return
    const origin = !route.conversation && selected?.origin_conversation
    const linkedChat = origin && convList.find(c => c.id === origin)
    let path = linkedChat && !linkedChat.archived ? conversationPath(linkedChat.id)+location.pathname+location.search+location.hash : ''
    if (!path && !phone && view && !route.id && !location.hash && route.panel === undefined && !route.view && defaultTask)
      path = taskPath(defaultTask.id,view.id)
    if (path) {history.replaceState(history.state,'',path); setRoute(readRoute())}
  },[view,selected,route,phone,conversations?.data])
  const columns = useColumns(viewWidth, phone, panelOpen)
  // What waits only to be looked at is seen once it is on the screen.
  const inSight = visible ? (route.now ? [peek] : [!(phone && (panelOpen || columns.drawer)) && view?.id, routeOpen && !cardOpen && selected && openTask]).filter(id => id && attention[id]?.state === 'wait' && !attention[id].ask).join() : ''
  const [seenError,setSeenError] = useState('')
  useEffect(() => {
    if (inSight) request('/api/seen', {ids: inSight.split(',')}).then(() => setSeenError(''), err => setSeenError(errorText(err)))
  }, [inSight])
  const [panelMounted, setPanelMounted] = useState(panelOpen)
  useEffect(() => {
    if (panelOpen) { setPanelMounted(true); return }
    const timer = setTimeout(() => setPanelMounted(false), matchMedia('(prefers-reduced-motion: reduce)').matches ? 0 : 240)
    return () => clearTimeout(timer)
  }, [panelOpen])
  const {drawer, sideVisible, openSidebar, collapse} = columns
  const toggle = (next: 'projects' | FindKind | HelpTab) => { columns.setDrawer(false); setOver(v => v === next ? '' : next) }
  const find = () => toggle('all')
  function selectProject(repo: string) {
    setOver(''); setProject(repo)
    if (repo) chooseRepo(repo)
    if (!repo || route.now || route.archive) return
    if (!starting) { if (repo !== (view?.repo || selected?.repo)) navigate('/') }
    else if (!hasWords(draft.read().words)) draft.choose({repo})
  }
  const connectionError = disconnected ? say('다시 연결 중… (놓친 사건만 받음)') : ''
  const error = tasks?.error || projects?.error || accounts?.error || conversations?.error || unsent?.error || chat?.error
  const newRepo = project || (draftRepo ?? projects?.data?.[0]?.repo ?? '')
  const repo = view?.repo || selected?.repo || (fresh.start.repo ?? newRepo)
  const selectRepo = (chosen: string) => {chooseRepo(chosen); if (project) setProject(chosen)}
  const repoName = view?.playground ? say('플레이그라운드') : projects?.data?.find(p => p.repo === repo)?.name || repo.split(/[\\/]/).pop()
  const title = convList.find(c => c.id === conv)?.title || view?.title
  const chatTitle = route.archive ? say('보관함') : title || route.conversation || (route.id ? route.id+' '+(selected?.title || '') : say('새 대화'))
  const titleTask = !conv || (phone && routeOpen && !cardOpen) ? selected : undefined
  const refreshAll = () => {refresh(); refreshChat(); refreshDetail(); setListVersion(v=>v+1)}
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
  const renaming = rows.value.renaming?.place === 'title' && rows.value.renaming.id === conv && <Rename id={conv} title={title || ''} place="title"/>
  const cleanupError = health?.data?.cleanup_error && <div><ErrorBand stage={say('자료 정리')} text={health.data.cleanup_error}/>{health.data.grants?.map(g => <div key={g.ticket} className="cleanup-grant source-text"><code>{g.path}</code><GrantAccess {...g}/></div>)}</div>
  const notices = <>
    <DesktopStatus/>
    {health?.data?.port_error && <ErrorBand stage={say('콘솔 포트')} text={health.data.port_error}/>}
    {health?.data?.notification_error && <ErrorBand stage={say('상태 갱신')} text={health.data.notification_error}/>}
  </>
  const closePanel = !desktop && <IconButton name="close" label={say('패널 닫기')} title={tip(say('패널 닫기'), 'panel')} onClick={togglePanel}/>
  const views = useMemo(() => conversationViews(conv, view), [conv, view])
  const choices = [views, chatTasks.map(taskChoice), [...(opened[conv] || []).map(fileChoice), ...(visuals[conv] || []).map(visualChoice)]].filter(group => group.length)
  const quick = conv && !cardOpen && <PanelQuick views={views} current={route.id ? '' : route.view || 'todos'} choose={chooseView}/>
  const panelToggle = !route.now && (conv || route.id || panelOpen) ? togglePanel : undefined
  const picker = (current: PanelChoice) => <ViewPicker current={current} groups={choices} choose={chooseView}/>
  const head = (current: PanelChoice, extra?: ReactNode) => <><header className="phead">{picker(current)}{extra}{closePanel}</header>{quick}</>
  // The terminal takes the focus when it opens. One that was only hidden is asked to.
  function toggleTerminal() {
    if (route.view === 'terminal' && !cardOpen) togglePanel()
    else chooseView('terminal')
    requestAnimationFrame(() => document.querySelector<HTMLElement>('.panel:not([inert]) .term textarea')?.focus())
  }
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
  const standing = route.now ? undefined : attention[conv || route.id]
  useActions({
    find, findAction: () => toggle('actions'), stars: () => toggle('stars'), save: !!view && !route.now && (() => void saveChat(conv, title || conv).catch(toastFailure)), findFile: !!view && !route.now && (() => toggle('files')),
    project: () => toggle('projects'),
    archive: !!view && !route.now && standing?.state !== 'work' && !standing?.ask && (() => void archive('conversation', view.id).catch(toastFailure)),
    rename: !!view && !route.now && (() => rows.value.rename(conv, 'title')),
    unsettle: !route.now && items.some(i => i.id === (conv || openTask) && canWait(i)) && (() => void rows.unsettle([conv || openTask]).catch(toastFailure)),
    snooze: !!view && !route.now && (() => {
      const {right = 120, bottom = 80} = rowOf(conv, 'side')?.getBoundingClientRect() ?? {}
      rows.value.open(conv, 'side', {x: right - 40, y: bottom}, 'snooze')
    }),
    newChat: () => void openNew(), now: toggleNow,
    next,
    prevArea: () => moveArea(-1), nextArea: () => moveArea(1),
    side: sideVisible ? collapse : openSidebar, panel: panelToggle, toggleTerminal: !!conv && !route.now && toggleTerminal,
    ...!route.now && Object.fromEntries(views.map(v => [v.key, () => chooseView(v.key)])),
    archived: () => navigate('/archive'), settings: () => navigate('/settings/general'), notices: () => navigate('/settings/notify'), keys: () => toggle('keys'), guide: () => toggle('guide'),
  })
  // A question for the assistant goes in the message box, after what is there; the person sends it.
  function ask(question: string, about: File) {
    if (route.now) toggleNow()
    draft.add(question, about)
    setOver('')
    requestAnimationFrame(() => act('box'))
  }
  // A file or the changes are read again only when the conversation may have changed files:
  // a tool call that can write, a turn ending, or the turn backups changing (a restore).
  const filesVersion = JSON.stringify([view?.items.findLast(i => i.calls?.some(c => ['edit','shell','mcp'].includes(c.kind)))?.id, view?.status, view?.turns.length, view?.turns.at(-1)?.seq])
  // The canvas is read again whenever its board changes, here or in another tab.
  const canvasVersion = view?.canvas.rev ?? 0
  function jumpToWord(seq: number, fromTodos = false) {
    setJump(j => j + 1)
    const path = fromTodos ? conversationPath(conv) : location.pathname + location.search
    // Going from word to word is one step back.
    navigate(path + '#word-' + seq, fromTodos ? {panel:false} : {panel:route.panel, card:route.card}, !fromTodos && location.hash.startsWith('#word-'))
  }
  /** Opens a conversation at a message. With words it opens the search of the conversation at them. */
  function openAt(id: string, event: number, query = '') {
    setFinding(was => query ? {chat: id, query, event, n: (was?.n ?? 0) + 1} : undefined)
    setJump(j => j + 1)
    navigate(conversationPath(id) + (query ? '' : '#item-' + event))
  }
  // The agent graph moves the chat: to its end, or to the tool call a reading model served. A phone sheet closes to show it.
  function toChat(call?: number) {
    if (call) setJump(j => j + 1)
    navigate(location.pathname + location.search + (call ? '#call-' + call : ''), {panel: phone ? false : history.state?.panel})
    const box = document.querySelector('.chat')
    if (!call && box) box.scrollTop = box.scrollHeight
  }
  const routePanel = route.view === 'terminal' ? <>{head(viewChoice('terminal'))}
      <Suspense><TerminalView key={conv} conversation={conv} version={chatVersion + '/' + terminalsVersion} phone={phone} choice={{shell: route.shell, job: route.job}}
        choose={({shell, job}) => navigate(panelPath(conv,'terminal',{shell, job}))} openFile={openFile} canReveal={view?.can_reveal}/></Suspense></> :
    route.view === 'agents' ? <>{head(viewChoice('agents'))}
      {view && <AgentPanel view={view} version={chatVersion + '/' + agentsVersion} compact={phone} chat={toChat} go={path => navigate(path)}/>}</> :
    route.view === 'canvas' ? <Canvas key={conv} conversation={conv} version={canvasVersion} frame={route.frame} add={addComment}
      head={extra => head(viewChoice('canvas'), extra)}/> :
    route.view === 'visual' ? <VisualView key={route.visual} conversation={conv} id={route.visual}
      head={(title, extra) => head(visualChoice({id: route.visual, title}), extra)} toCanvas={visualActions.toCanvas}/> :
    route.view === 'file' ? <FileView key={route.file} conversation={conv} path={route.file} line={route.line} version={filesVersion} commented={commented} add={addComment}
      canReveal={view?.can_reveal} head={extra => head(fileChoice(route.file), extra)}/> :
    route.view === 'changes' ? <>{head(viewChoice('changes'))}
      <ConversationChanges conversation={conv} turns={view?.turns || []} turn={route.turn} file={route.file} hit={{line: route.line, deleted: route.old}} version={filesVersion}
        choose={turn => navigate(panelPath(conv,'changes',{turn:turn === 'all' ? '' : turn}))} openFile={openFile} commented={commented} add={addComment}/></> :
    route.view === 'todos' || !route.id ? <>{head(viewChoice('todos'))}
      <Todos key={view?.id} id={view?.id || ''} items={view?.todos || []} refresh={refreshAll} jump={seq => jumpToWord(seq,true)}/></> :
    panelDetail ? <Panel accounts={accounts?.data?.accounts || []} key={route.id} quick={quick} picker={picker(taskChoice(panelDetail.summary))} detail={panelDetail} route={route} version={detailVersion}
      navigate={navigate} archive={() => archive('task',route.id)} close={desktop ? undefined : togglePanel} connectionError={connectionError} refresh={refreshAll}/> :
    <><header className="phead"><span className="panel-load" role="status">{detail?.error}</span>{closePanel}</header>{quick}{!detail?.error && <Loading label={say('Task를 읽는 중…')}/>}</>
  return <InternationalizationProvider locale={locale} messages={{'ko-KR': koKR}}><Theme theme={theme} mode={mode}><PreferencesContext value={preferences}><Rows value={rows.value}>
    {desktop && <TitleBar controls={{
      sideVisible, toggleSide:sideVisible ? collapse : openSidebar, find,
      panelOpen, togglePanel:panelToggle,
      panelButton:cardClose, title:route.now ? say('현황') : route.archive ? say('보관함') : titleTask?.title ?? title, rename:renaming, standing, waiting:queue.length, next,
    }}/>}
    <div className={['frame', panelOpen ? '' : 'closed', sideVisible ? '' : 'side-hidden', route.now ? 'covered' : '', columns.overlay ? 'overlay-side' : '', columns.dragging ? 'dragging' : ''].join(' ')}
      style={columns.style}
      onDragStart={e => e.dataTransfer.setData(pageDragType, '')}>
      {drawer && <div className="drawer-shade" onClick={collapse}/>}
      <div className="side-wrap" inert={!sideVisible}>
        <Sidebar items={scopedItems} all={items} live={attention} conversation={route.now ? '' : route.conversation} now={route.now} archive={!route.now && route.archive} picks={rows.value.picks.picking && (!route.now || drawer)} listing={listing} more={() => setListing(listing + 20)} project={project} projects={projects?.data || []}
          accounts={accounts?.data?.accounts || []} providers={accounts?.data?.providers || []} current={route.now ? '' : route.id} unread={unread}
          start={repo => { if (repo !== undefined) chooseRepo(repo); void openNew(repo) }} unsent={unsent?.data ?? []} written={starting && !route.now ? route.start : -1} attach={(id, files) => void attachTo(id, files)} navigate={navigate} collapse={desktop ? undefined : collapse} find={desktop ? undefined : find} />
      </div>
      {sideVisible && !columns.overlay && <div {...columns.sideGrip}/>}
      <Under value={route.now}><main className="main" inert={drawer || route.now || phone && panelOpen}>
        {/* The app's title bar says everything this row would over the archive. */}
        {!(desktop && !phone && route.archive) && <header className={phone ? 'ptop' : 'head'}>{!desktop && !sideVisible && <IconButton name="side" label={say('옆 막대 열기')} title={tip(say('옆 막대 열기'), 'side')} onClick={openSidebar}/>}
          {(!phone || desktop) && repoName && !route.archive && <span className="crumb">{repoName}</span>}
          {!desktop && renaming || <h1 className={desktop && (route.archive || (titleTask ?? view)?.title) ? 'visually-hidden' : 'ttl'}>{chatTitle}</h1>}
          {!desktop && !phone && <Standing at={standing}/>}
          {health?.data?.cleaning && <span className="cleaning" role="status"><Busy/>{say('샌드박스 정리 중')}</span>}
          <div className="meta">{view && !phone && <>{chatTasks.length > 0 && <span>{say('Task {n}개', {n: chatTasks.length})}</span>}<TokenUsage usage={view.usage}/></>}
            {(!desktop || phone) && <NextButton waiting={queue.length} next={next}/>}
            {!desktop && phone && <IconButton name="search" label={say('찾기')} title={tip(say('찾기'), 'find')} onClick={find}/>}
            {!desktop && !route.archive && (phone || route.id || route.conversation) && <IconButton name={panelOpen ? 'panelOn' : 'panel'} label={panelOpen ? say('패널 닫기') : say('패널 열기')} title={tip(panelOpen ? say('패널 닫기') : say('패널 열기'), 'panel')} aria-expanded={panelOpen} onClick={togglePanel}/>}</div>
        </header>}
        {!(phone && panelOpen) && notices}
        {cleanupError}
        {canvasError && <ErrorBand stage={say('캔버스에 넣기')} text={canvasError}/>}
        {(error || detail?.error || seenError || preferences.error) && <div className="banner err" role="alert">{error || detail?.error || seenError || preferences.error}</div>}
        {conv && !view && !chat?.error && <LoadingChat/>}
        {route.archive && <Archive project={project} projects={projects?.data || []} version={resetVersion+archiveVersion} navigate={navigate} refresh={refreshArchives}/>}
        {view && <Chat key={'chat-'+view.id} view={view} finding={finding?.chat === view.id ? finding : undefined} setFinding={setFinding} accounts={accounts?.data} tasks={chatTasks} current={panelOpen && !cardOpen ? route.id : ''} openFile={conv ? openFile : undefined} visual={conv ? visualActions : undefined} open={chooseTask}
          filesVersion={filesVersion} navigate={navigate} jumpToWord={jumpToWord}
          commandOutput={commandOutput} stream={live.id === view.id ? live.parts : view.stream} refresh={refreshAll} anchor={route.hash} jump={jump} addComment={addComment}/>}
        {view?.status === 'error' && <div className="ccol err-col"><div><ChatError view={view} accounts={accounts?.data} version={version} refresh={refreshAll}/></div></div>}
        {!route.archive && (!route.conversation || view) && (!route.id || selected && !selected.archived || view) && <Composer version={version} listVersion={listVersion} key={view?.id || selected?.id || draft.key} view={view} cli={view ? undefined : selected}
          conversations={convList} listed={!!conversations?.data && !!projects?.data} accounts={accounts?.data} draft={draft} openComment={openComment}
          projects={projects?.data || []} project={repo} selectRepo={chosen => { selectRepo(chosen); draft.choose({repo: chosen}) }} navigate={navigate} refresh={refreshAll} setCard={setCard} openCard={openCard} answered={answered}/>}
      </main>
      <aside className={phone ? 'panel sheet' : 'panel'} aria-label={say('패널')} inert={!panelOpen || drawer || route.now}>
        <div className="grab"/>
        {phone && panelOpen && notices}
        {panelOpen && !phone && <div {...columns.panelGrip}/>}
        {(panelOpen || panelMounted) && <Keep open={panelOpen}>
          {cardOpen && <><header className="phead"><b className="card-title">{card.title}</b>
            {!desktop && <IconButton ref={cardClose} name="close" label={say('패널 닫기')} onClick={togglePanel}/>}</header>
            {conv && <PanelQuick views={views} current="" choose={chooseView}/>}
            <div className="pbody" key={card.id}>{card.body}</div></>}
          {/* The route's panel stays mounted under the card view so its state survives. */}
          {routeOpen && <div className="route-panel" hidden={cardOpen}>{routePanel}</div>}
        </Keep>}
      </aside></Under>
      {route.now && <Overview items={listed(scopedItems, listing).filter(i => !i.at.until)} live={attention} open={peek} setOpen={setPeek} inert={drawer} projects={projects?.data || []} repo={newRepo} selectRepo={selectRepo} write={async text => { (await openNew()).add(text) }}
        settle={list => void rows.settleAll(list).catch(toastFailure)} archive={list => void rows.archiveAll(list).catch(toastFailure)}
        accounts={accounts?.data} version={version} navigate={navigate} refresh={refreshAll}>
        {!desktop && (phone || !sideVisible) && <header className={phone ? 'ptop' : 'head'}>{!sideVisible && <IconButton name="side" label={say('옆 막대 열기')} title={tip(say('옆 막대 열기'), 'side')} onClick={openSidebar}/>}<h1 className="ttl">{say('현황')}</h1></header>}
        {notices}
        {cleanupError}
        {(error || seenError || preferences.error) && <div className="banner err" role="alert">{error || seenError || preferences.error}</div>}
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
        <Find start={over} conversations={convList} live={attention} here={view?.playground ? '' : repo} openAt={openAt} tasks={scoped} projects={projects?.data || []} repo={view?.repo || ''} openFile={openFile} close={() => setOver('')} navigate={navigate}/>}</Suspense>}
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
