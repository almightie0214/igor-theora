import type { GrantRequest } from './conversation'
import { GrantAccess } from './Sandbox'
import { lazy, memo, Suspense, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore, type CSSProperties, type PointerEvent as ReactPointerEvent, type ReactNode } from 'react'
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
import { act, listenKeys, tip, useActions } from './actions'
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
import { readRoute, screenKey, type Section } from './route'
import { errorText, isStopped, loginNotice, onLoginRequired, type AccountList, type Project, type Task, conversationEndpoint, conversationPath, panelPath, request, taskPath, isRunning, taskEndpoint } from './api'
import { theme } from './theme'
import { Tips } from './Tips'
import { Toast, toast } from './Toast'
import { beep } from './sound'
import { Loading, LoadingChat } from './Loading'
import { connectEvents, streamParts, type StreamPart } from './events'
import { activeChat, Sidebar } from './Sidebar'
import { Panel, ErrorBand } from './Panel'
import { PermissionSettings } from './PermissionSettings'
import { ModelSettings } from './ModelSettings'
import { Accounts } from './Accounts'
import { Usage } from './Usage'
import { DesktopStatus, useDesktop } from './Desktop'
import { TitleBar } from './TitleBar'
import { GeneralSettings } from './GeneralSettings'
import { PreferencesContext, useSavedPreferences } from './preferences'
import { draftOf } from './draft'
import { SettingsModal } from './Settings'
import { McpSettings } from './McpSettings'
import { SkillSettings } from './SkillSettings'
import { Inbox } from './Inbox'
import { TokenUsage } from './TokenUsage'
import type { Detail } from './detail'
import { IconButton } from './icons'
import { useEscape } from './menu'
import { mainMin, panelMin, panelWidth, readPreference, savePreference, sideClamp, sideMax, sideMin } from './layout'
import { useRead } from './useRead'
import { locale, say } from './text'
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

function App({desktop}: {desktop: boolean}) {
  const [route, setRoute] = useState(() => readRoute())
  const settingsPage = route.settings
  // Settings open over the screen shown last, here or on the next visit.
  useEffect(() => { if (route.screen) savePreference(screenKey, route.screen) }, [route.screen])
  const [project, setProject] = useState('')
  // The folder a new conversation starts in: the last chosen, an empty string for no project, or none chosen yet.
  const [draftRepo,setDraftRepo] = useState(() => readPreference('theora.project'))
  function chooseRepo(repo:string) {setDraftRepo(repo); savePreference('theora.project',repo)}
  const [viewWidth, setViewWidth] = useState(window.innerWidth)
  const [collapsed, setCollapsed] = useState(false)
  const [drawer, setDrawer] = useState(false)
  // The window over the screen: a kind of finding, or a part of the help.
  const [over, setOver] = useState<'' | 'projects' | FindKind | HelpTab>('')
  const [dragging, setDragging] = useState<'' | 'side' | 'panel'>('')
  const [preferred, setPreferred] = useState(() => Number(readPreference('theora.panel.width')) || 500)
  const [sideWidth, setSideWidth] = useState(() => sideClamp(Number(readPreference('theora.side.width')) || 288))
  const [resetVersion, setResetVersion] = useState(0)
  const [archiveVersion, setArchiveVersion] = useState(0)
  const [settingsVersion, setSettingsVersion] = useState(0)
  const preferences = useSavedPreferences(settingsVersion)
  const mode = preferences.theme
  const [version, setVersion] = useState(0)
  const [detailVersion, setDetailVersion] = useState(0)
  const [disconnected, setDisconnected] = useState(false)
  const [listVersion,setListVersion] = useState(0)
  const [chatVersion,setChatVersion] = useState(0)
  const refreshChat = () => setChatVersion(v => v+1)
  const currentChat = useRef(route.conversation)
  const revision = useRef(0)
  const outputRevision = useRef(0)
  const [commandOutput,setCommandOutput] = useState('')
  const recoverStream = useRef(true)
  const recoveryTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const [live,setLive] = useState<{id:string; parts:StreamPart[]}>({id:'',parts:[]})
  useLayoutEffect(() => {currentChat.current=route.conversation; revision.current++; setCommandOutput(''); recoverStream.current=true; clearTimeout(recoveryTimer.current); setLive({id:route.conversation,parts:[]})},[route.conversation])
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
    agents: (tasks, background) => { if (background) refreshChat(); if (background || chatTaskIds.current.some(id => tasks.has(id))) setAgentsVersion(v => v + 1) },
    terminals: () => setTerminalsVersion(v => v + 1),
    settings: () => {refreshArchives(); setSettingsVersion(v => v + 1); refreshChat(); refreshDetail()},
    refreshDetail,
    reset: () => { setResetVersion(v => v + 1); refresh(); refreshDetail(); refreshChat(); setListVersion(v=>v+1) },
    connection: state => {if (state !== 'open') recoverStream.current=true; setDisconnected(state === 'error')},
  }), [])
  useEffect(() => {
    function resize() { setViewWidth(window.innerWidth) }
    window.addEventListener('resize', resize)
    return () => window.removeEventListener('resize', resize)
  }, [])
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
  const conversations = useRead<Conversation[]>('/api/conversations?project='+encodeURIComponent(project),listVersion)
  const allConversations = useRead<Conversation[]>(project ? '/api/conversations' : '',listVersion)
  const convList = conversations?.data || []
  const repos = [...new Set([...allTasks.map(t => t.repo), ...(allConversations?.data || convList).map(c => c.repo)])].sort()
  const projects = useRead<Project[]>('/api/projects', JSON.stringify([resetVersion, repos]))
  const accounts = useRead<AccountList>('/api/accounts', version)
  const health = useRead<{cleaning: boolean; cleanup_error?: string; port_error?: string; grants?: GrantRequest[]}>('/api/health', resetVersion+archiveVersion)
  const listedState = allTasks.find(t => t.id === openTask)?.display_status
  const detail = useRead<Detail>(openTask ? taskEndpoint(openTask) : '', JSON.stringify([detailVersion, listedState]), undefined, true)
  const lastDetail = useRef<Detail | undefined>(undefined)
  useLayoutEffect(() => { if (detail?.data) lastDetail.current = detail.data }, [detail?.data])
  const panelDetail = detail?.error ? undefined : detail?.data || (lastDetail.current?.summary.id === route.id ? lastDetail.current : undefined)
  const selected = detail?.data?.summary || allTasks.find(t => t.id === route.id)
  const scoped = project ? allTasks.filter(t => t.repo === project) : allTasks
  const appUnread = useDesktop()?.errors?.filter(e => !e.read).length ?? 0
  const unread = appUnread + scoped.reduce((n, t) => n + (t.unread || 0), 0)
  useEffect(() => {
    const count = appUnread + allTasks.reduce((n, t) => n + (t.unread || 0), 0)
    document.title = [(allConversations?.data || convList).some(c => c.status === 'asking') && '!', allTasks.some(isRunning) && '●', count > 0 && '(' + count + ')', 'Theora'].filter(Boolean).join(' ')
  }, [appUnread,tasks?.data,conversations?.data,allConversations?.data])
  // Tells by ear that a conversation has begun to wait for the person.
  const everyChat = project ? allConversations?.data : conversations?.data
  const asking = everyChat?.filter(c => c.status === 'asking').map(c => c.id).join('\n')
  const asked = useRef(asking)
  useEffect(() => {
    const before = asked.current?.split('\n')
    asked.current = asking
    if (preferences.sound && before && asking?.split('\n').some(id => id && !before.includes(id))) beep()
  }, [asking])
  const phone = viewWidth < 760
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
    setRoute(next); setDrawer(false)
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
  // Line comments wait above the composer with the rest of the draft until the next words carry them.
  const draft = draftOf(conv)
  const comments = useSyncExternalStore(draft.subscribe, draft.comments)
  const commented = useMemo(() => new Set(comments.map(commentKey)), [comments])
  const addComment = (c: PanelComment) => draft.change({comments: [...comments, c]})
  useEffect(() => {
    if (!route.screen) return
    const origin = !route.conversation && selected?.origin_conversation
    const linkedChat = origin && (allConversations?.data || convList).find(c => c.id === origin)
    let path = linkedChat && !linkedChat.archived ? conversationPath(linkedChat.id)+location.pathname+location.search+location.hash : ''
    if (!path && !phone && view && !route.id && !location.hash && route.panel === undefined && !route.view && defaultTask)
      path = taskPath(defaultTask.id,view.id)
    if (path) {history.replaceState(history.state,'',path); setRoute(readRoute())}
  },[view,selected,route,phone,conversations?.data,allConversations?.data])
  const [seenError,setSeenError] = useState('')
  useEffect(() => {
    if (!view || document.hidden || phone && (panelOpen || drawer)) return
    let active = true
    request(conversationEndpoint(view.id)+'/seen',{}).then(() => {
      if (active) {setSeenError(''); if (view.unread) setListVersion(v=>v+1)}
    }).catch(err => {if (active) setSeenError(errorText(err))})
    return () => {active=false}
  },[view?.id,view?.active_at,chatVersion,phone,panelOpen,drawer])
  // The sidebar turns into a drawer when it would squeeze the conversation below its minimum beside the panel,
  // and dragging it stops where it would.
  const sideRoom = panelOpen ? viewWidth - panelMin - mainMin : sideMax
  const fitSide = (value: number) => sideClamp(Math.min(value, sideRoom))
  const overlaySide = phone || panelOpen && viewWidth < sideWidth + panelMin + mainMin
  const sidebarWidth = collapsed || overlaySide ? 0 : sideWidth
  const width = panelWidth(preferred, viewWidth, sidebarWidth)
  const [panelMounted, setPanelMounted] = useState(panelOpen)
  useEffect(() => {
    if (panelOpen) { setPanelMounted(true); return }
    const timer = setTimeout(() => setPanelMounted(false), matchMedia('(prefers-reduced-motion: reduce)').matches ? 0 : 240)
    return () => clearTimeout(timer)
  }, [panelOpen])
  const sideVisible = overlaySide ? drawer : !collapsed
  useEscape(overlaySide && drawer, () => setDrawer(false))
  const openSidebar = () => { if (overlaySide) setDrawer(true); else setCollapsed(false) }
  const collapse = () => overlaySide ? setDrawer(false) : setCollapsed(true)
  const toggle = (next: 'projects' | FindKind | HelpTab) => { setDrawer(false); setOver(v => v === next ? '' : next) }
  const find = () => toggle('all')
  function selectProject(repo: string) {
    setOver(''); setProject(repo)
    if (repo) chooseRepo(repo)
    if (repo && repo !== (view?.repo || selected?.repo) && !route.inbox) navigate('/')
  }
  const drag = useRef({ x: 0, width: 0, pointer: -1 })
  function resize(value: number) {
    const next = panelWidth(value, viewWidth, sidebarWidth)
    setPreferred(next)
    savePreference('theora.panel.width', String(next))
  }
  function resizeSide(value: number) {
    const next = fitSide(value)
    setSideWidth(next)
    savePreference('theora.side.width', String(next))
  }
  function startDrag(which: 'side' | 'panel', e: ReactPointerEvent<HTMLDivElement>) {
    if (e.button !== 0 || !e.isPrimary) return
    drag.current = {x: e.clientX, width: which === 'side' ? sideWidth : width, pointer: e.pointerId}
    e.currentTarget.setPointerCapture(e.pointerId)
    setDragging(which)
  }
  useEffect(() => {
    if (!dragging) return
    const start = drag.current
    let next = start.width
    function move(event: PointerEvent) {
      if (event.pointerId !== start.pointer) return
      if (dragging === 'side') setSideWidth(next = fitSide(start.width + event.clientX - start.x))
      else setPreferred(next = panelWidth(start.width + start.x - event.clientX, viewWidth, sidebarWidth))
    }
    function finish() {
      savePreference(dragging === 'side' ? 'theora.side.width' : 'theora.panel.width', String(next))
      setDragging('')
    }
    function release(event: PointerEvent) {
      if (event.pointerId !== start.pointer) return
      if (event.type === 'pointerup') move(event)
      finish()
    }
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', release)
    window.addEventListener('pointercancel', release)
    window.addEventListener('blur', finish)
    return () => {
      window.removeEventListener('pointermove', move)
      window.removeEventListener('pointerup', release)
      window.removeEventListener('pointercancel', release)
      window.removeEventListener('blur', finish)
    }
  }, [dragging, viewWidth, sidebarWidth])
  const connectionError = disconnected ? say('다시 연결 중… (놓친 사건만 받음)') : ''
  const error = tasks?.error || projects?.error || accounts?.error || conversations?.error || chat?.error
  const repo = view?.repo || selected?.repo || project || (draftRepo ?? projects?.data?.[0]?.repo ?? '')
  const repoName = view?.playground ? say('플레이그라운드') : projects?.data?.find(p => p.repo === repo)?.name || repo.split(/[\\/]/).pop()
  const chatTitle = view?.title || everyChat?.find(c => c.id === conv)?.title || route.conversation || (route.id ? route.id+' '+(selected?.title || '') : say('새 대화'))
  const titleTask = !conv || (phone && routeOpen && !cardOpen) ? selected : undefined
  const refreshAll = () => {refresh(); refreshChat(); refreshDetail(); setListVersion(v=>v+1)}
  async function archive(kind: 'task' | 'conversation', id: string) {
    const endpoint = kind === 'task' ? taskEndpoint(id) : conversationEndpoint(id)
    await request(endpoint + '/archive', {})
    const current = readRoute(), here = location.pathname + location.search
    const shown = (kind === 'task' ? current.id : current.conversation) === id
    if (shown) navigate('/')
    refreshArchives()
    toast(kind === 'task' ? say('{id} Task를 보관했습니다', {id}) : say('‘{name}’ 대화를 보관했습니다', {name: (allConversations?.data || convList).find(c => c.id === id)?.title || id}), async () => {
      // Opening an archived one brings it back.
      await request(endpoint)
      refreshArchives()
      if (shown) navigate(here)
    })
  }
  const cleanupError = health?.data?.cleanup_error && <div><ErrorBand stage={say('자료 정리')} text={health.data.cleanup_error}/>{health.data.grants?.map(g => <div key={g.ticket} className="cleanup-grant source-text"><code>{g.path}</code><GrantAccess {...g}/></div>)}</div>
  const notices = <>
    <DesktopStatus/>
    {health?.data?.port_error && <ErrorBand stage={say('콘솔 포트')} text={health.data.port_error}/>}
  </>
  const closePanel = !desktop && <IconButton name="close" label={say('패널 닫기')} title={tip(say('패널 닫기'), 'panel')} onClick={togglePanel}/>
  const views = useMemo(() => conversationViews(conv, view), [conv, view])
  const choices = [views, chatTasks.map(taskChoice), [...(opened[conv] || []).map(fileChoice), ...(visuals[conv] || []).map(visualChoice)]].filter(group => group.length)
  const quick = conv && !cardOpen && <PanelQuick views={views} current={route.id ? '' : route.view || 'todos'} choose={chooseView}/>
  const panelToggle = !route.inbox && (conv || route.id || panelOpen) ? togglePanel : undefined
  const picker = (current: PanelChoice) => <ViewPicker current={current} groups={choices} choose={chooseView}/>
  const head = (current: PanelChoice, extra?: ReactNode) => <><header className="phead">{picker(current)}{extra}{closePanel}</header>{quick}</>
  // The terminal takes the focus when it opens. One that was only hidden is asked to.
  function toggleTerminal() {
    if (route.view === 'terminal' && !cardOpen) togglePanel()
    else chooseView('terminal')
    requestAnimationFrame(() => document.querySelector<HTMLElement>('.panel:not([inert]) .term textarea')?.focus())
  }
  const stopped = scoped.filter(isStopped)
  const nextStopped = stopped[(stopped.findIndex(t => t.id === route.id) + 1) % stopped.length]
  useActions({
    find, findAction: () => toggle('actions'), findFile: !!view && (() => toggle('files')),
    project: () => toggle('projects'),
    archive: !!view && !activeChat(view) && (() => void archive('conversation', view.id).catch(e => toast(errorText(e)))),
    newChat: () => navigate('/'), inbox: () => navigate('/inbox'),
    nextStopped: nextStopped && (() => navigate(taskPath(nextStopped.id, nextStopped.origin_conversation))),
    prevArea: () => moveArea(-1), nextArea: () => moveArea(1),
    side: sideVisible ? collapse : openSidebar, panel: panelToggle, toggleTerminal: !!conv && toggleTerminal,
    ...Object.fromEntries(views.map(v => [v.key, () => chooseView(v.key)])),
    settings: () => navigate('/settings/general'), keys: () => toggle('keys'), guide: () => toggle('guide'),
  })
  // A question for the assistant goes in the message box, after what is there; the person sends it.
  function ask(question: string, about: File) {
    if (route.inbox) navigate('/')
    draftOf(conv).add(question, about)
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
  return <InternationalizationProvider locale={locale} messages={{'ko-KR': koKR}}><Theme theme={theme} mode={mode}><PreferencesContext value={preferences}>
    {desktop && <TitleBar controls={{
      sideVisible, toggleSide:sideVisible ? collapse : openSidebar, find,
      panelOpen, togglePanel:panelToggle,
      panelButton:cardClose, conversation:view, task:titleTask,
    }}/>}
    <div className={['frame', panelOpen ? '' : 'closed', sideVisible ? '' : 'side-hidden', overlaySide ? 'overlay-side' : '', dragging ? 'dragging' : ''].join(' ')}
      style={{'--sw': sidebarWidth + 'px', '--side-w': sideWidth + 'px', '--pw': width + 'px'} as CSSProperties}
      onDragStart={e => e.dataTransfer.setData(pageDragType, '')}>
      {overlaySide && drawer && <div className="drawer-shade" onClick={() => setDrawer(false)}/>}
      <div className="side-wrap" inert={!sideVisible}>
        <Sidebar archive={id => archive('conversation', id)} conversations={convList} conversation={route.conversation} inbox={route.inbox} project={project} projects={projects?.data || []} tasks={allTasks}
          accounts={accounts?.data?.accounts || []} providers={accounts?.data?.providers || []} current={route.id} unread={unread}
          navigate={navigate} collapse={desktop ? undefined : collapse} find={desktop ? undefined : find} />
      </div>
      {sideVisible && !overlaySide && <div className="side-grip" role="separator" aria-label={say('옆 막대 폭 (끌거나 ←/→)')} aria-orientation="vertical"
        aria-valuemin={sideMin} aria-valuemax={fitSide(sideMax)} aria-valuenow={sideWidth} tabIndex={0}
        title={say('끌어서 옆 막대 폭 바꾸기 · 두 번 누르면 288')} onDoubleClick={() => resizeSide(288)}
        onKeyDown={e => { if (['ArrowLeft','ArrowRight'].includes(e.key)) { e.preventDefault(); resizeSide(sideWidth + (e.key === 'ArrowLeft' ? -16 : 16)) } }}
        onPointerDown={e => startDrag('side', e)}/>}
      {!route.inbox ? <main className="main" inert={overlaySide && drawer || phone && panelOpen}>
        <header className={phone ? 'ptop' : 'head'}>{!desktop && !sideVisible && <IconButton name="side" label={say('옆 막대 열기')} title={tip(say('옆 막대 열기'), 'side')} onClick={openSidebar}/>}
          {(!phone || desktop) && repoName && <span className="crumb">{repoName}</span>}
          <h1 className={desktop && (titleTask ?? view)?.title ? 'visually-hidden' : 'ttl'}>{chatTitle}</h1>
          {health?.data?.cleaning && <span className="cleaning" role="status"><i className="dot run pulse"/>{say('샌드박스 정리 중')}</span>}
          <div className="meta">{view && !phone && <>{chatTasks.length > 0 && <span>{say('Task {n}개', {n: chatTasks.length})}</span>}<TokenUsage usage={view.usage}/></>}
            {!desktop && phone && <IconButton name="search" label={say('찾기')} title={tip(say('찾기'), 'find')} onClick={find}/>}
            {!desktop && (phone || route.id || route.conversation) && <IconButton name={panelOpen ? 'panelOn' : 'panel'} label={panelOpen ? say('패널 닫기') : say('패널 열기')} title={tip(panelOpen ? say('패널 닫기') : say('패널 열기'), 'panel')} aria-expanded={panelOpen} onClick={togglePanel}/>}</div>
        </header>
        {!(phone && panelOpen) && notices}
        {cleanupError}
        {canvasError && <ErrorBand stage={say('캔버스에 넣기')} text={canvasError}/>}
        {(error || detail?.error || seenError || preferences.error) && <div className="banner err" role="alert">{error || detail?.error || seenError || preferences.error}</div>}
        {conv && !view && !chat?.error && <LoadingChat/>}
        {view && <Chat key={'chat-'+view.id} view={view} accounts={accounts?.data} tasks={chatTasks} current={panelOpen && !cardOpen ? route.id : ''} openFile={conv ? openFile : undefined} visual={conv ? visualActions : undefined} open={chooseTask}
          filesVersion={filesVersion} navigate={navigate} jumpToWord={jumpToWord}
          commandOutput={commandOutput} stream={live.id === view.id ? live.parts : view.stream} refresh={refreshAll} anchor={location.hash} jump={jump} addComment={addComment}/>}
        {view?.status === 'error' && <div className="ccol err-col"><div><ChatError view={view} accounts={accounts?.data} version={version} refresh={refreshAll}/></div></div>}
        {(!route.conversation || view) && (!route.id || selected && !selected.archived || view) && <Composer version={version} listVersion={listVersion} key={view?.id || selected?.id || 'new'} view={view} cli={view ? undefined : selected}
          conversations={allConversations?.data || convList} listed={!!conversations?.data && !!projects?.data} accounts={accounts?.data} draft={draft} openComment={openComment}
          projects={projects?.data || []} project={repo} selectRepo={chosen => {chooseRepo(chosen); if (project) setProject(chosen)}} navigate={navigate} refresh={refreshAll} setCard={setCard} openCard={openCard}/>}
      </main> : <div className="main" inert={overlaySide && drawer}>
        {notices}
        {cleanupError}
        {error && <div className="banner err" role="alert">{error}</div>}
        <Inbox project={project} version={version} resetVersion={resetVersion} unread={unread} navigate={navigate} connectionError={connectionError} refresh={refresh} openSidebar={desktop ? undefined : openSidebar}/>
      </div>}
      {!route.inbox && <aside className={phone ? 'panel sheet' : 'panel'} aria-label={say('패널')} inert={!panelOpen || overlaySide && drawer}>
        <div className="grab"/>
        {phone && panelOpen && notices}
        {panelOpen && !phone && <div className="grip" role="separator" aria-label={say('패널 폭 (끌거나 ←/→)')} aria-orientation="vertical"
          aria-valuemin={panelMin} aria-valuemax={panelWidth(760, viewWidth, sidebarWidth)} aria-valuenow={width} tabIndex={0}
          title={say('끌어서 패널 폭 바꾸기 · 두 번 누르면 500')} onDoubleClick={() => { setPreferred(500); savePreference('theora.panel.width', '500') }}
          onKeyDown={e => { if (['ArrowLeft','ArrowRight'].includes(e.key)) { e.preventDefault(); resize(width + (e.key === 'ArrowLeft' ? 16 : -16)) } }}
          onPointerDown={e => startDrag('panel', e)}/>}
        {(panelOpen || panelMounted) && <Keep open={panelOpen}>
          {cardOpen && <><header className="phead"><b className="card-title">{card.title}</b>
            {!desktop && <IconButton ref={cardClose} name="close" label={say('패널 닫기')} onClick={togglePanel}/>}</header>
            {conv && <PanelQuick views={views} current="" choose={chooseView}/>}
            <div className="pbody" key={card.id}>{card.body}</div></>}
          {/* The route's panel stays mounted under the card view so its state survives. */}
          {routeOpen && <div className="route-panel" hidden={cardOpen}>{routePanel}</div>}
        </Keep>}
      </aside>}
      {settingsPage && <SettingsModal section={settingsPage} choose={(s: Section) => navigate('/settings/'+s)} close={() => navigate(readPreference(screenKey) || '/')}>
        {settingsPage === 'accounts' ? <Accounts version={version} data={accounts?.data} error={accounts?.error} refresh={refresh}/> :
          settingsPage === 'models' ? <ModelSettings version={version} accounts={accounts?.data} refresh={refresh}/> :
          settingsPage === 'tokens' ? <Usage project={project} version={version+listVersion} providers={accounts?.data?.providers || []} accounts={accounts?.data?.accounts || []}/> :
          settingsPage === 'permissions' ? <PermissionSettings projects={projects?.data || []}/> :
          settingsPage === 'mcp' ? <McpSettings version={settingsVersion}/> :
          settingsPage === 'skills' ? <SkillSettings version={settingsVersion}/> :
          <GeneralSettings version={resetVersion+archiveVersion} refresh={refreshArchives}/>}
      </SettingsModal>}
      {over && <Suspense fallback={null}>{over === 'keys' || over === 'guide' ? <Help tab={over} choose={setOver} ask={ask} close={() => setOver('')}/> :
        over === 'projects' ? <Projects projects={projects?.data || []} chosen={project} none={{name: say('모든 프로젝트'), icon: 'folders'}} pick={selectProject} close={() => setOver('')}/> :
        <Find start={over} conversations={convList} tasks={scoped} projects={projects?.data || []} repo={view?.repo || ''} openFile={openFile} close={() => setOver('')} navigate={navigate}/>}</Suspense>}
      <Tips/>
    </div>
    <Toast/>
  </PreferencesContext></Theme></InternationalizationProvider>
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
