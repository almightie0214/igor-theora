import type { GrantRequest } from './conversation'
import { GrantAccess } from './Sandbox'
import { lazy, Suspense, useEffect, useEffectEvent, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import { createRoot } from 'react-dom/client'
import { InternationalizationProvider } from '@astryxdesign/core/i18n'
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
import { act, listenKeys, tip, Under, useActions, useKeys } from './actions'
import { Busy, listed, listItems, queueOf, Standing, type Attentions } from './attention'
import { pageDragType } from './Attachments'
import { living, type Conversation } from './conversation'
import { readOver, readScreen, type Screen } from './route'
import { barring, begin, cover, leftAt, look, readPage, renamed, settle, usePage, visit } from './page'
import { addTab, blank, frontOf, partOf, go, holdsPanel, inUse, lookOf, pick, reopen, shownTab, shut, type Layout, type Look } from './tabs'
import { loginNotice, onLoginChange, checkLogin, unsaved } from './login'
import { type AccountList, type AccountProvider, type Project, type Task, conversationEndpoint, conversationPath, panelPath, request, taskPath, taskEndpoint } from './api'
import { theme } from './theme'
import { useZoom } from './useZoom'
import { Tips } from './Tips'
import { Toast, toast, toastFailure } from './Toast'
import { ring } from './sound'
import { connectEvents, rereadChats } from './events'
import { Side, type Around } from './Side'
import { PanelBox } from './PanelBox'
import { focusPanel, usePanel, type Stance } from './usePanel'
import { Sidebar } from './Sidebar'
import { ErrorBand } from './Panel'
import { LoadingChat } from './Loading'
import { Leads, useLeads } from './open'
import { Going } from './GoingBack'
import { PointMenu } from './PointMenu'
import { PermissionSettings } from './PermissionSettings'
import { ModelSettings } from './ModelSettings'
import { NewModels } from './NewModels'
import { rolesPath, type RoleSettings } from './roles'
import { Accounts } from './Accounts'
import { UpdateBanner, UpdateQuestion } from './Update'
import { Usage } from './Usage'
import { showWaiting } from './badge'
import { DesktopStatus, inApp, useDesktop } from './Desktop'
import { useOwnPages } from './ownPages'
import { NextButton, TitleBar } from './TitleBar'
import { ScreenSettings } from './ScreenSettings'
import { VoiceBar } from './VoiceBar'
import { useVoice } from './useVoice'
import { PreferencesContext, useSavedPreferences } from './preferences'
import { draftOf, emptyStart, hasUnsavedDraft, hasWords, startOf, type Unsent } from './draft'
import { PaneHead, Pane, Panes } from './Panes'
import { ProblemBanners, problemLines, type Problems } from './Problems'
import { rereadPulls } from './pulls'
import { SettingsModal } from './Settings'
import { innerPath } from './settingRows'
import { MemorySettings } from './MemorySettings'
import { McpSettings } from './McpSettings'
import { SkillSettings } from './SkillSettings'
import { AppSettings } from './AppSettings'
import { StorageSettings } from './StorageSettings'
import { AlertSettings } from './AlertSettings'
import { Overview } from './Overview'
import { newSchedulePath, schedulesPath } from './schedule'
import { Schedules } from './Schedules'
import { Archive, withSides } from './Archive'
import { Compare } from './Compare'
import { comparedIn, comparedWith, folded, modelOf } from './compared'
import { Providers } from './connection'
import { Rename, Rows, useRows } from './rows'
import { TokenUsage } from './TokenUsage'
import { IconButton } from './icons'
import { oneLine } from './Secret'
import { Recent } from './Recent'
import { TabBar, type About } from './TabBar'
import { useTabs } from './useTabs'
import { pairFits, readPreference, savePreference } from './layout'
import { hidden, lookNow, setLook } from './look'
import { useColumns, useViewWidth } from './useColumns'
import { useRead } from './useRead'
import { useSeen } from './useSeen'
import { Guard } from './Guard'
import { locale, say } from './text'
import type { Finding } from './ChatFind'
import type { FindKind } from './Find'
import type { HelpTab } from './Help'

// Astryx already includes English.
const catalog = locale === 'ko-KR' ? await import('@astryxdesign/core/locales/ko-KR.generated.js')
  : locale === 'ja-JP' ? await import('@astryxdesign/core/locales/ja-JP.generated.js')
  : locale === 'zh-CN' ? await import('@astryxdesign/core/locales/zh-CN.generated.js') : undefined
const messages = catalog && {[locale]: catalog.default}

const Find = lazy(() => import('./Find'))
const Help = lazy(() => import('./Help'))
const Projects = lazy(() => import('./Projects'))

// Goes round the parts of the screen in sight and gives the focus to where a person would start in each.
function moveArea(by: number) {
  const areas = [...document.querySelectorAll<HTMLElement>('.side, .chat, .cbox textarea, .panel')].filter(a => !a.closest('[inert]'))
  const at = areas.findIndex(a => a.contains(document.activeElement))
  const area = areas[((at < 0 && by < 0 ? 0 : at) + by + areas.length) % areas.length]
  const first = area?.matches('.panel') ? area.querySelector<HTMLElement>('.panel-view:not([hidden]) :is(.term textarea, .page-hole)') || area.querySelector<HTMLElement>('.panel-view:not([hidden])')
    : area?.matches('.side') && (area.querySelector<HTMLElement>('[aria-current=page]') || area.querySelector<HTMLElement>('button, input, textarea, select'))
  ;(first || area)?.focus({preventScroll: true})
}

function onVisibility(update: () => void) {
  document.addEventListener('visibilitychange', update)
  return () => document.removeEventListener('visibilitychange', update)
}

const noProviders: AccountProvider[] = []
const draftFor = ({conversation, start, id}: Screen) => conversation ? draftOf(conversation) : startOf(start, id)
/** Names what a side shows as long as it is the same, also when a new conversation gets its number. */
const sideKey = (route: Screen) => route.conversation || route.id || (route.archive || route.compare ? route.side : draftFor(route).key)

function App({desktop}: {desktop: boolean}) {
  const {layout, now, schedules, settings, inner, hash} = usePage(), viewWidth = useViewWidth(), phone = viewWidth < 760
  // Where the list of sections is always in sight, its address opens the first of them.
  const settingsPage = settings === 'list' && !phone ? 'screen' : settings
  const [voicePinned, setVoicePinned] = useState(false)
  const toggleVoice = useEffectEvent(async () => {
    const result = await voice.toggle()
    if (result === 'started' || result === 'failed') setVoicePinned(true)
    else if (result === 'stopped') setVoicePinned(false)
    else if (result === 'setup') navigate(innerPath('speech'))
  })
  useEffect(() => {
    const toggle = () => {void toggleVoice()}
    const host = window as Window & {theoraVoiceReady?: boolean; theoraVoiceTogglePending?: boolean}
    window.addEventListener('theora-voice-toggle', toggle)
    host.theoraVoiceReady = true
    if (host.theoraVoiceTogglePending) {host.theoraVoiceTogglePending = false; toggle()}
    return () => {host.theoraVoiceReady = false; window.removeEventListener('theora-voice-toggle', toggle)}
  }, [])

  const tab = shownTab(layout ?? blank), routes = tab.sides.map((side, j) => ({...readScreen(side), hash: j === tab.on ? hash : ''})), route = routes[tab.on]
  const [project, setProject] = useState('')
  // The folder a new conversation starts in: the last chosen, an empty string for no project, or none chosen yet.
  const [draftRepo,setDraftRepo] = useState(() => readPreference('theora.project'))
  function chooseRepo(repo:string) {setDraftRepo(repo); savePreference('theora.project',repo)}
  // The conversation alone, or the panel over it. Neither changes what the tab holds.
  const [alone, setAlone] = useState(false), [wide, setWide] = useState(false)
  const plain = () => {setAlone(false); setWide(false)}
  // What the sides on the screen tell of themselves.
  const [stances, setStances] = useState<Record<string, Stance>>({})
  const zen = alone && !phone
  const [settingsVersion, setSettingsVersion] = useState(0)
  const [scheduleVersion, setScheduleVersion] = useState(0)
  const preferences = useSavedPreferences(settingsVersion)
  useKeys(preferences.keys)
  const mode = preferences.theme
  const panel = usePanel({layout: layout ?? blank, now: now, phone, zen, plain, unhide: () => setAlone(false), stances, preferences, move: next => move(next), remember: (...closed) => tabs.remember(...closed)})
  useOwnPages(layout, panel, desktop)
  const panelOpen = panel.open, cardOpen = !!panel.card, fronts = tab.sides.map((_, j) => frontOf(panel.tab, j)), lows = tab.sides.map((_, j) => partOf(panel.tab, panel.low, j))
  useEffect(() => { if (!panelOpen) setWide(false) }, [panelOpen])
  const big = wide && panelOpen && !zen && !phone && !now, panelShown = panelOpen && !zen
  /** Two conversations stand beside each other, unless the person keeps to one for a while. */
  const roomy = !!tab.sides[1] && !phone && !big && pairFits(viewWidth, panelOpen || holdsPanel(tab)), pair = roomy && !zen
  const visible = useSyncExternalStore(onVisibility, () => !document.hidden)
  // The window over the screen: a kind of finding, or a part of the help.
  const [over, setOver] = useState<'' | 'projects' | FindKind | HelpTab>('')
  const [resetVersion, setResetVersion] = useState(0)
  const [archiveVersion, setArchiveVersion] = useState(0)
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
  const openTask = fronts[tab.on]?.id ?? '', shownTasks = [...fronts, ...lows].flatMap(part => part?.id || []), currentTasks = useRef(shownTasks)
  useLayoutEffect(() => { currentTasks.current = shownTasks })
  const refresh = () => setVersion(v => v + 1)
  const refreshDetail = () => setDetailVersion(v => v + 1)
  const refreshArchives = () => {
    refresh()
    setListVersion(v => v+1)
    setArchiveVersion(v => v+1)
  }
  const refreshAll = () => {refresh(); refreshDetail(); setListVersion(v=>v+1)}
  useEffect(() => connectEvents({
    currentTasks: () => currentTasks.current,
    conversations: () => setListVersion(v => v+1),
    refreshState: refresh,
    attention: (items, whole) => setAttention(last => Object.fromEntries(Object.entries({...whole ? {} : last, ...items}).filter(([, at]) => at)) as Attentions),
    sound: ring,
    settings: () => {refreshArchives(); setSettingsVersion(v => v + 1); rereadChats(); rereadPulls(); refreshDetail()},
    schedules: () => setScheduleVersion(v => v + 1),
    refreshDetail,
    reset: () => { setResetVersion(v => v + 1); refreshAll(); rereadChats() },
    connection: state => setDisconnected(state === 'error'),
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
  useLayoutEffect(() => { Object.assign(document.documentElement.dataset, {accent: preferences.accent, diff: preferences.diff}) }, [preferences.accent, preferences.diff])
  useZoom()
  const tasks = useRead<Task[]>('/api/tasks', version)
  const allTasks = tasks?.data || []
  const conversations = useRead<Conversation[]>('/api/conversations',listVersion)
  const convList = conversations?.data || []
  const repos = [...new Set([...allTasks.map(t => t.repo), ...convList.map(c => c.project)])].sort()
  const projects = useRead<Project[]>('/api/projects', JSON.stringify([resetVersion, repos]))
  const accounts = useRead<AccountList>('/api/accounts', version), roleSettings = useRead<RoleSettings>(rolesPath, version)
  const health = useRead<{cleaning: boolean; cleanup_error?: string; port_error?: string; notification_error?: string; grants?: GrantRequest[]}>('/api/health', resetVersion+archiveVersion)
  // A file mended by hand tells nobody, so opening its section looks again.
  const problems = useRead<Problems>('/api/problems', JSON.stringify([resetVersion, settingsVersion, settingsPage]))
  const chat = convList.find(c => c.id === conv), task = allTasks.find(t => t.id === (openTask || route.id))
  const scoped = project ? allTasks.filter(t => t.repo === project) : allTasks
  const appErrors = useDesktop()?.errors
  // Errors of the app that were settled and can still be brought back, and conversations whose archiving the server has yet to tell of.
  const [away, setAway] = useState<string[]>([])
  const hide = (ids: string[], on: boolean) => setAway(now => on ? [...now, ...ids] : now.filter(id => !ids.includes(id)))
  const items = useMemo(() => listItems(convList, allTasks, appErrors || [], attention).filter(i => !away.includes(i.id)), [conversations?.data, tasks?.data, appErrors, attention, away])
  const groups = useMemo(() => folded(items), [items])
  const scopedItems = project ? items.filter(i => i.repo === project) : items
  const unread = scopedItems.filter(i => i.at.state === 'wait').length
  // Every project counts here: a browser tab or the app's button in the taskbar stands for the whole console.
  const count = items.filter(i => i.at.state === 'wait').length
  useEffect(() => {
    document.title = [items.some(i => i.at.state === 'work') && '●', count > 0 && '(' + count + ')', 'Theora'].filter(Boolean).join(' ')
  }, [items])
  useEffect(() => showWaiting(count), [count])
  /** The person goes somewhere. */
  function move(next: Layout, hash = '', replace = false) {
    panel.left(next)
    visit(next, hash, replace)
    // A place in the conversation is not to be seen under the panel.
    if (hash) setWide(false)
    setOver(''); setPeek(''); columns.setDrawer(false)
  }
  /** A Task shows beside the conversation it came from, as long as that one is not archived. */
  function beside(address: string) {
    const {conversation, id, compare} = readScreen(address), [one, other] = comparedIn(convList, compare)
    // Nothing is left to compare the last one with.
    if (one && !other) return conversationPath(one.id)
    const origin = !conversation && id && convList.find(c => c.id === allTasks.find(t => t.id === id)?.origin_conversation)
    return origin && !origin.archived ? conversationPath(origin.id) + address : address
  }
  /** Whether all that an address names is there. */
  const exists = (address: string) => {
    const {conversation, id, start, compare} = readScreen(address)
    return (!compare || comparedIn(convList, compare).length > 0) && (!conversation || convList.some(c => c.id === conversation && !c.archived)) && (!id || allTasks.some(t => t.id === id && !t.archived)) && (!start || !!unsent?.data?.some(u => u.id === start))
  }
  const names = (address: string, ids: string[]) => { const {conversation, id, compare} = readScreen(address); return ids.includes(conversation) || ids.includes(id) || !!compare && comparedIn(convList, compare).every(c => ids.includes(c.id)) }
  const last = useRead<unknown>(leftAt, 0)
  const read = !!conversations?.data && !!tasks?.data && !!unsent?.data && (!leftAt || !!last)
  useLayoutEffect(() => {
    if (layout || !read) return
    const called = history.state?.tab
    begin(exists, last?.data)
    if (called) void openNew(undefined, true)
  }, [read])
  const pop = useEffectEvent(() => {
    setOver('')
    columns.setDrawer(false)
    // The person pressed the key that opens a new conversation from any program.
    if (layout && history.state?.tab) return void openNew(undefined, true, true)
    const last = history.state?.panel as Look | null | undefined, over = readOver()
    if (over.now || over.settings || !layout) return look()
    const {path, side} = readScreen(location.pathname + location.search)
    // Going back must not bring back what was archived. What the app or a notice asked for the person chose.
    const archived = [...convList, ...allTasks].filter(i => i.archived).map(i => i.id), stored = (address: string) => names(address, archived)
    if (last !== undefined && stored(side)) { toast(side.startsWith('/task/') ? say('보관한 Task입니다') : say('보관한 대화입니다')); return settle(layout) }
    const {shell, chat: asked, side: of} = readScreen(last?.at ?? ''), {shells, sides} = stances[of] ?? {}
    if (shell && shells && !shells.shells.some(s => s.n === shell)) { toast(say('끝난 터미널입니다')); return settle(layout) }
    if (asked && sides && !sides.some(({id}) => id === asked)) { toast(say('닫은 곁질문입니다')); return settle(layout) }
    const to = beside(path)
    // A conversation requested from outside the page must not stay hidden under a full-screen panel.
    if (last === undefined) setWide(false)
    const panel = last === undefined ? lookOf(to) ?? (phone ? null : undefined) : last && barring(last, stored)
    move(go(layout, to, panel), location.hash, true)
  })
  useEffect(() => {
    // Use the same path as a Windows notification, even if the address hasn't changed.
    const notice = (event: MessageEvent) => {
      const path = event.data?.notice
      if (event.origin !== location.origin || typeof path !== 'string' || !/^\/(?:c\/[\w-]+|task\/[\w-]+|now(?:\/schedules)?)$/.test(path)) return
      if (location.pathname + location.search + location.hash !== path) history.pushState({}, '', path)
      else history.replaceState({}, '', path)
      pop()
      event.ports[0]?.postMessage(true)
    }
    const worker = navigator.serviceWorker
    worker?.addEventListener('message', notice)
    window.addEventListener('popstate', pop)
    return () => {
      worker?.removeEventListener('message', notice)
      window.removeEventListener('popstate', pop)
    }
  }, [])
  /** Goes to an address, or changes what the panel shows beside it. */
  function navigate(address: string, change?: Partial<Look>, replace = false, from?: string) {
    const {layout} = readPage(), over = readOver(address)
    if (over.now || over.settings || !layout) { cover(address); return columns.setDrawer(false) }
    const to = beside(address), how = change ?? lookOf(to), {side, hash} = readScreen(to)
    move(go(how && shownTab(layout).sides.includes(side) ? panel.held() : layout, to, how, from), hash, replace)
    if (how && (how.open || how.card)) setAlone(false)
    if (how?.open) focusPanel(how.at)
  }
  // The overview lies over the screen that is open, which comes back as it was when the overview is closed.
  const before = useRef<Element | null>(null)
  const uncover = () => { const {layout} = readPage(); if (layout) visit(layout) }
  function endVoice() {
    setVoicePinned(false)
    voice.pause()
  }
  function toggleNow() {
    if (now && phone && columns.drawer) return columns.setDrawer(false)
    if (!now) {
      before.current = document.activeElement
      return navigate('/now')
    }
    uncover()
    setPeek('')
    requestAnimationFrame(() => (before.current as HTMLElement | null)?.focus({preventScroll:true}))
  }
  const plainPage = route.archive || !!route.compare, starting = !conv && !route.id && !plainPage
  const draft = draftFor(route)
  const start = useSyncExternalStore(draft.subscribe, () => draft.read().start)
  /** Opens an empty box for a new conversation, in a tab of its own when it is asked to. */
  async function openNew(repo?: string, add = false, replace = false) {
    const next = await emptyStart(repo)
    const {layout} = readPage()
    if (add && layout) move(addTab(layout, '/'), '', replace)
    else navigate('/')
    if (!matchMedia('(pointer: coarse)').matches) requestAnimationFrame(() => act('box'))
    return next
  }
  /** Files dropped on a row wait in that conversation's box, or with an empty id in one for a new conversation. */
  async function attachTo(id: string, files: File[]) {
    if (id) navigate(conversationPath(id))
    ;(id ? draftOf(id) : await openNew()).take(files)
  }
  useEffect(() => {
    for (const side of layout?.tabs.flatMap(tab => tab.sides) ?? []) renamed(side, readScreen(beside(side)).side)
  }, [layout, tasks?.data, conversations?.data])
  // One that was archived or deleted, here or elsewhere, leaves with its row. One just brought back stays, though the list at hand does not have it yet.
  const alive = useRef<string[]>([])
  useEffect(() => {
    const live = [...convList, ...allTasks].filter(i => !i.archived).map(i => i.id), gone = alive.current.filter(id => !live.includes(id))
    alive.current = live
    // One that comes back later shows again.
    if (gone.length) hide(gone, false)
    if (layout && gone.length) leave(gone)
  }, [tasks?.data, conversations?.data])
  const columns = useColumns(viewWidth, phone, panelOpen && !big, roomy, zen)
  const [seenError,setSeenError] = useState('')
  useSeen(visible && now ? [peek] : [], attention, setSeenError)
  const {drawer, sideVisible, collapse} = columns
  const openSidebar = () => {setAlone(false); columns.openSidebar()}
  const toggle = (next: 'projects' | FindKind | HelpTab) => { columns.setDrawer(false); setOver(v => v === next ? '' : next) }
  const find = () => toggle('all')
  function selectProject(repo: string) {
    setOver(''); setProject(repo)
    if (repo) chooseRepo(repo)
    if (!repo || now || plainPage) return
    if (!starting) { if (repo !== (chat?.project || task?.repo)) navigate('/') }
    else if (!hasWords(draft.read().words)) draft.choose({project: repo})
  }
  const connectionError = disconnected ? say('다시 연결 중… (놓친 사건만 받음)') : ''
  const error = tasks?.error || projects?.error || accounts?.error || conversations?.error || unsent?.error || last?.error || seenError || preferences.error
  const newRepo = project || (draftRepo ?? projects?.data?.[0]?.repo ?? '')
  const voice = useVoice({conversation: !now && !route.archive && !chat?.archived ? conv : '', project:!now && starting ? (start.project ?? newRepo) : newRepo, model:!now && starting ? start.model : undefined, mode:!now && starting ? start.mode : undefined, planning:!now && starting ? start.planning : undefined, version:version + listVersion, settingsVersion, navigate, refresh:refreshAll, attention})
  const voiceDocked = voicePinned || voice.active || voice.phase !== 'idle'
  const compared = comparedIn(convList, route.compare)[0], repo = (chat ?? compared)?.project || task?.repo || (start.project ?? newRepo)
  const selectRepo = (chosen: string) => {chooseRepo(chosen); if (project) setProject(chosen)}
  const repoName = living(chat)?.playground ? say('플레이그라운드') : projects?.data?.find(p => p.repo === repo)?.name || repo.split(/[\\/]/).pop()
  /** Closes what shows one of these, also under the overview. Returns the way back. */
  function leave(ids: string[]) {
    const {layout, closed} = shut(readPage().layout!, address => names(address, ids))
    settle(layout)
    return () => settle(closed.reduce(reopen, readPage().layout!))
  }
  /** Takes conversations off the screen before the server answers. Returns the way back. */
  function takeAway(ids: string[]) {
    hide(ids, true)
    const back = leave(ids)
    return () => { hide(ids, false); back() }
  }
  async function archive(kind: 'task' | 'conversation', id: string) {
    const endpoint = kind === 'task' ? taskEndpoint(id) : conversationEndpoint(id)
    // A Task tells on its own screen why it stays.
    let back = kind === 'task' ? undefined : takeAway([id])
    const {sides} = await request<{sides: number}>(endpoint + '/archive', {}).catch(e => { back?.(); throw e })
    back ??= leave([id])
    refreshArchives()
    toast(withSides(kind === 'task' ? say('{id} Task를 보관했습니다', {id}) : say('‘{name}’ 대화를 보관했습니다', {name: hidden(convList.find(c => c.id === id)?.title || id)}), sides), async () => {
      // Opening an archived one brings it back.
      await request(endpoint)
      refreshArchives()
      back!()
    })
  }
  function about(side: string): About {
    const screen = readScreen(side), {conversation, id, archive, compare} = screen, chat = convList.find(c => c.id === conversation)
    if (compare) return {id: side, name: say('비교: {name}', {name: oneLine(comparedIn(convList, compare)[0]?.title ?? '')}), at: groups.find(i => i.id === 'compare-' + compare)?.at}
    return {id: sideKey(screen), label: living(chat)?.label?.id, at: attention[conversation || id], model: comparedWith(convList, chat).length > 0 ? modelOf(living(chat)!) : undefined,
      name: conversation ? oneLine(chat?.title || conversation) : id ? oneLine(allTasks.find(t => t.id === id)?.title || id) : archive ? say('보관함') : say('새 대화')}
  }
  const tabs = useTabs({layout: layout ?? blank, now, phone, zen, big, plain, held: panel.held, reopenItem: panel.reopen, move, left: panel.left, beside, uncover, openNew: () => void openNew(undefined, true), exists, about})
  const leads = useLeads({go: (address, apart) => { if (apart && tabs.open) tabs.open(address); else navigate(address) },
    write: (words, project) => void openNew(project).then(box => box.add(words))})
  // One tab tells the name of a side that has no room.
  const tabBar = !phone && layout && (layout.tabs.length > 1 || !!tab.sides[1] && !pair && !now && !zen) && <Guard name={say('탭')} of={JSON.stringify(layout)}><TabBar {...tabs.bar} pair={pair && !now}/></Guard>
  function projectOf(side: string) {
    const {conversation, id, start, compare} = readScreen(side), repo = (comparedIn(convList, compare)[0] ?? convList.find(c => c.id === conversation) ?? unsent?.data?.find(u => u.id === start))?.project ?? allTasks.find(t => t.id === id)?.repo
    return projects?.data?.find(p => p.repo === repo)?.name ?? ''
  }
  const rows = useRows({items, desktop, openTab: tabs.open, openBeside: tabs.beside, tabChoices: tabs.choices, shown: now ? [] : [conv, openTask], fold: ids => { if (ids.includes(peek)) setPeek('') }, navigate, takeAway, refresh: refreshArchives,
    archive: id => archive('conversation', id), hide})
  const queue = queueOf(scopedItems).filter(i => now || i.id !== (conv || openTask))
  function next() {
    const to = queue[0]
    if (to) navigate(to.chat ? conversationPath(to.id) : taskPath(to.id))
    else toast(say('확인할 대화가 없습니다'))
  }
  function answered(side: string) {
    const to = side === inUse(readPage().layout!) && preferences.after_answer === 'next' && queue.find(i => i.chat)
    if (to) navigate(conversationPath(to.id))
  }
  const togglePanel = !now && (conv || route.id || panelOpen) ? () => act('panel') : undefined
  const voiceBarLabel = voiceDocked ? say('음성 바 닫기') : say('음성 바 열기')
  const toggleVoiceBar = () => { if (voiceDocked) endVoice(); else setVoicePinned(true) }
  // What a question on the side came to is told where the way to it is.
  const sideNews = !panelShown && panel.items.some(item => attention[readScreen(item).chat]?.state === 'wait')
  const panelLabel = panelShown ? say('패널 닫기') : say('패널 열기') + (sideNews ? ' · ' + say('확인할 곁질문이 있습니다') : '')
  const inPanel = () => panelShown && !!document.activeElement?.closest('.panel')
  function widen() {
    setWide(!big)
    setAlone(false)
    if (!panelOpen) act('panel')
  }
  useActions({
    voice: toggleVoiceBar,
    find, findAction: () => toggle('actions'), stars: () => toggle('stars'), findFile: !!chat && !now && (() => toggle('files')),
    project: () => toggle('projects'),
    newChat: () => void openNew(), now: toggleNow,
    next,
    prevArea: () => moveArea(-1), nextArea: () => moveArea(1),
    side: sideVisible ? collapse : openSidebar,
    closeTab: !phone && (() => { if (now) uncover(); else if (inPanel()) panel.closeFront(); else tabs.close() }),
    focus: !phone && (() => {setAlone(!zen); setWide(false)}), bigPanel: !phone && togglePanel && widen,
    archived: () => navigate('/archive'), schedules: () => navigate(schedulesPath), newSchedule: () => navigate(newSchedulePath), settings: () => navigate('/settings'), hide: () => setLook({hide: !lookNow().hide}), notices: () => navigate('/settings/alerts'), keys: () => toggle('keys'), guide: () => toggle('guide'),
  })
  // A question for the assistant goes in the message box, after what is there; the person sends it.
  function ask(question: string, about: File) {
    if (now) toggleNow()
    draft.add(question, about)
    setOver('')
    requestAnimationFrame(() => act('box'))
  }
  /** Opens a conversation at a message. With words it opens the search of the conversation at them. */
  function openAt(id: string, event: number, query = '') {
    setFinding(was => query ? {chat: id, query, event, n: (was?.n ?? 0) + 1} : undefined)
    setJump(j => j + 1)
    setWide(false)
    navigate(conversationPath(id) + (query ? '' : '#item-' + event))
  }
  const around: Around = {desktop, phone, drawer, visible, now: now, zen, big, plain, widen, items, conversations: convList, tasks: allTasks, projects: projects?.data || [], accounts: accounts?.data, attention,
    listed: !!conversations?.data && !!tasks?.data && !!projects?.data, version, listVersion, detailVersion, connectionError, rows, refresh: refreshAll, seenError: setSeenError, archive, answered, openNew}
  const [slot, setSlot] = useState<HTMLElement | null>(null), [lowSlot, setLowSlot] = useState<HTMLElement | null>(null)
  const cardClose = useRef<HTMLButtonElement>(null), opener = useRef<HTMLElement>(null)
  function openCard(side: string, id: string) {
    if (panel.card?.id === id && !zen) return
    if (phone) opener.current = document.activeElement as HTMLElement
    navigate(side, {card: side + '#' + id}, false, side)
  }
  // A phone sheet makes the conversation inert: while the card sheet is open focus is in it, and when it closes focus
  // returns to the button that opened it. Leaving phone width forgets that button.
  useLayoutEffect(() => {
    if (!phone) opener.current = null
    else if (cardOpen) cardClose.current?.focus()
    else opener.current?.focus()
  }, [cardOpen, phone])
  // Keys go to the side in use: the box on the other lets go of them.
  useLayoutEffect(() => {
    const at = document.activeElement as HTMLElement | null
    if (at?.closest('.panes > :not(.on)')) at.blur()
  }, [route.side])
  function use(j: number) {
    const layout = readPage().layout!
    if (shownTab(layout).on !== j) move(pick(layout, layout.at, j))
  }
  const title = (chat ?? compared)?.title
  const standing = now ? undefined : route.compare ? groups.find(i => i.id === 'compare-' + route.compare)?.at : attention[conv || route.id]
  const renaming = rows.value.renaming?.place === 'title' && rows.value.renaming.id === conv && <Rename id={conv} title={title || ''} place="title"/>
  const titleTask = !conv || phone && panelOpen && !cardOpen ? task : undefined
  const chatTitle = route.archive ? say('보관함') : title || conv || (route.id ? route.id+' '+(task?.title || '') : say('새 대화'))
  const taskCount = items.find(i => i.id === conv)?.kids.length || 0
  const sideButton = !desktop && !sideVisible && <IconButton name="side" label={say('옆 막대 열기')} title={tip(say('옆 막대 열기'), 'side')} onClick={openSidebar}/>
  // A browser has no title bar for them.
  const headTabs = !desktop && tabBar, tabDrop = phone ? undefined : tabs.bar.drop.handlers
  const notices = <>
    <DesktopStatus/>
    <UpdateBanner/>
    <NewModels newer={roleSettings?.data?.newer}/>
    {health?.data?.port_error && <ErrorBand stage={say('콘솔 포트')} text={health.data.port_error}/>}
    {health?.data?.notification_error && <ErrorBand stage={say('상태 갱신')} text={health.data.notification_error}/>}
  </>
  const cleaning = health?.data?.cleaning && <span className="cleaning" role="status"><Busy/>{say('샌드박스 정리 중')}</span>
  const errors = <>
    {health?.data?.cleanup_error && <div><ErrorBand stage={say('자료 정리')} text={health.data.cleanup_error}/>{health.data.grants?.map(g => <div key={g.ticket} className="cleanup-grant source-text"><code>{g.path}</code><GrantAccess {...g}/></div>)}</div>}
    {error && <div className="banner err" role="alert">{error}</div>}
  </>
  const tell = (side: string, stance?: Stance) => setStances(({[side]: _, ...rest}) => stance ? {...rest, [side]: stance} : rest)
  const sides = tab.sides.map((side, j) => {
    const r = routes[j], on = j === tab.on, {conversation} = r
    const own = [panel.low, ...panel.items].filter(item => readScreen(item).side === side)
    // A side without room is still there while the panel has something of it.
    if (!on && !pair && !(panelOpen && own.length) && panel.card?.side !== side) return undefined
    const pane = {on, use: () => use(j), hidden: !on && !pair, head: pair && <PaneHead of={about(side)} close={() => tabs.closeSide(j)}>{!j && cleaning}</PaneHead>}
    const to = (address: string, how?: Partial<Look>, replace?: boolean) => navigate(address, how, replace, side)
    return <Under key={sideKey(r)} value={now || !on}><Guard name={say('대화')}>{r.archive ? <Pane {...pane}><Archive project={project} projects={projects?.data || []} version={resetVersion+archiveVersion} navigate={to} refresh={refreshArchives}/></Pane>
      : r.compare ? <Pane {...pane}><Compare first={r.compare} around={around} shown={visible && !now && !drawer && !pane.hidden} navigate={to} pair={tabs.pair}/></Pane>
      : <Side pane={pane} panel={{open: panelOpen, front: fronts[j], low: lows[j], choosing: on && panel.under && !panel.at, card: panel.card?.side === side, shells: own.filter(item => readScreen(item).view === 'terminal'), pages: own.some(item => { const {view, own} = readScreen(item); return view === 'web' && !own }), toFiles: panel.toFiles, opens: panel.shells, shellLines: panel.shellLines, runCommand: panel.runCommand}}
        around={around} route={r} draft={draftFor(r)} repo={newRepo} selectRepo={selectRepo}
        finding={finding?.chat === conversation ? finding : undefined} setFinding={finding => {setFinding(finding); if (finding) setWide(false)}} jump={jump} jumpAgain={() => setJump(j => j + 1)}
        slot={slot} lowSlot={lowSlot} openCard={id => openCard(side, id)} swap={panel.swap} put={panel.put} follow={panel.follow} navigate={to} lost={panel.lost} tell={tell}/>}</Guard></Under>
  })
  return <InternationalizationProvider locale={locale} messages={messages}><Theme theme={theme} mode={mode}><PreferencesContext value={preferences}><Providers value={accounts?.data?.providers ?? noProviders}><Leads value={leads}><Rows value={rows.value}>
    {desktop && <TitleBar controls={{
      sideVisible, toggleSide:sideVisible ? collapse : openSidebar, find,
      panelOpen: panelShown, togglePanel, panelLabel, panelNews: sideNews,
      panelButton:cardClose, voiceBarOpen: voiceDocked, toggleVoiceBar, voiceBarLabel, voiceBarNews: voice.active, tabs:tabBar, drop:tabDrop,
      ...(!tabBar && (now || !pair)) && {title:now ? say('현황') : route.archive ? say('보관함') : titleTask?.title ?? title, rename:renaming, standing}, waiting:queue.length, next,
    }}/>}
    <div className={['frame', panelShown ? '' : 'closed', big ? 'big' : '', sideVisible ? '' : 'side-hidden', now ? 'covered' : '', voiceDocked ? 'voice-docked' : '', columns.overlay ? 'overlay-side' : '', columns.dragging ? 'dragging' : ''].join(' ')}
      style={columns.style}
      onDragStart={e => e.dataTransfer.setData(pageDragType, '')}>
      {drawer && <div className="drawer-shade" onClick={collapse}/>}
      <div className="side-wrap" inert={!sideVisible}>
        <Guard name={say('옆 막대')}><Sidebar items={scopedItems} all={items} live={attention} conversation={now ? '' : conv} now={now} archive={!now && route.archive} compare={now ? '' : route.compare} picks={rows.value.picks.picking && (!now || drawer)} listing={listing} more={() => setListing(listing + 20)} project={project} projects={projects?.data || []}
          accounts={accounts?.data?.accounts || []} providers={accounts?.data?.providers || []} problems={problems?.data} current={now ? '' : route.id} unread={unread}
          start={repo => { if (repo !== undefined) chooseRepo(repo); void openNew(repo) }} unsent={unsent?.data ?? []} written={starting && !now ? exists(route.side) ? route.start : 0 : -1} attach={(id, files) => void attachTo(id, files)} navigate={navigate} collapse={desktop ? undefined : collapse} find={desktop ? undefined : find} /></Guard>
      </div>
      {sideVisible && !columns.overlay && <div {...columns.sideGrip}/>}
      <main className="mid" inert={drawer || now || phone && panelOpen}>
        {/* Over the archive the app's title bar says everything this row would, and beside each other the sides tell their names themselves. */}
        {!(desktop && !phone && (plainPage || pair)) && <header className={phone ? 'ptop' : 'head'} {...tabDrop}>{sideButton}
          {!now && headTabs}
          {(!phone || desktop) && !headTabs && !pair && repoName && !route.archive && <span className={living(chat)?.playground ? 'crumb' : 'crumb priv'}>{repoName}</span>}
          {!desktop && !headTabs && !pair && renaming || <h1 className={headTabs || pair || desktop && (route.archive || titleTask?.title || title) ? 'visually-hidden' : 'ttl'}>{chatTitle}</h1>}
          {!desktop && !phone && !headTabs && !pair && <Standing at={standing}/>}
          {!pair && cleaning}
          <div className="meta">{chat && !phone && !pair && <>{taskCount > 0 && <span>{say('Task {n}개', {n: taskCount})}</span>}{!chat.archived && <TokenUsage usage={chat.usage}/>}</>}
            {(!desktop || phone) && <NextButton waiting={queue.length} next={next}/>}
            {!desktop && toggleVoiceBar && <IconButton name="mic" className={voice.active ? 'voice-toggle news' : 'voice-toggle'} label={voiceBarLabel} title={voiceBarLabel} aria-expanded={voiceDocked} onClick={toggleVoiceBar}/>}
            {!desktop && phone && <IconButton name="search" label={say('찾기')} title={tip(say('찾기'), 'find')} onClick={find}/>}
            {!desktop && !plainPage && (phone || route.id || conv) && <IconButton name={panelShown ? 'panelOn' : 'panel'} className={sideNews ? 'news' : ''} label={panelLabel} title={tip(panelLabel, 'panel')} aria-expanded={panelShown} onClick={() => act('panel')}/>}</div>
        </header>}
        {!(phone && panelOpen) && notices}
        {errors}
        {!layout ? <LoadingChat/> : <Panes pair={pair} drop={tabs.dropBeside}>{sides}</Panes>}
      </main>
      <aside className={phone ? 'panel sheet' : 'panel'} aria-label={say('패널')} inert={!panelShown || drawer || now}>
        <div className="grab"/>
        {phone && panelOpen && notices}
        {panelShown && !big && !phone && <div {...columns.panelGrip}/>}
        <PanelBox panel={panel} known={{side: route.side, stances, conversations: convList, tasks: allTasks, attention}} phone={phone} big={big} widen={widen} hide={!desktop && cardClose} front={setSlot} under={setLowSlot}/>
      </aside>
      {now && <Guard name={say('현황')} close={uncover}><Overview items={listed(folded(scopedItems), listing).filter(i => !i.at.until)} live={attention} open={peek} setOpen={setPeek} inert={drawer} projects={projects?.data || []} repo={newRepo} selectRepo={selectRepo} write={async text => { (await openNew()).add(text) }}
        settle={list => void rows.settleAll(list).catch(toastFailure)} archive={list => void rows.archiveAll(list).catch(toastFailure)}
        schedules={schedules && <Schedules project={project} repo={newRepo} projects={projects?.data || []} version={scheduleVersion + settingsVersion + resetVersion} navigate={navigate}/>}
        accounts={accounts?.data} version={version} navigate={navigate} refresh={refreshAll}>
        {!desktop && (phone || !sideVisible || headTabs) && <header className={phone ? 'ptop' : 'head'} {...tabDrop}>{sideButton}{headTabs}<h1 className={headTabs ? 'visually-hidden' : 'ttl'}>{say('현황')}</h1>{toggleVoiceBar && <div className="meta"><IconButton name="mic" className={voice.active ? 'voice-toggle news' : 'voice-toggle'} label={voiceBarLabel} title={voiceBarLabel} aria-expanded={voiceDocked} onClick={toggleVoiceBar}/></div>}</header>}
        {notices}
        {errors}
      </Overview></Guard>}
      {settingsPage && <SettingsModal section={settingsPage} inner={inner} line={hash.slice(1)} mend={problemLines(problems?.data).map(([, section]) => section)} go={navigate} close={uncover}>{settingsPage !== 'list' && <ProblemBanners section={settingsPage} problems={problems?.data}/>}<Guard name={say('설정')} of={settingsPage}>
        {settingsPage === 'accounts' ? <Accounts version={version} data={accounts?.data} error={accounts?.error} refresh={refresh} go={navigate} first={!!conversations?.data && !convList.length} start={() => void openNew()}/> :
          settingsPage === 'models' ? <ModelSettings version={version} accounts={accounts?.data} refresh={refresh} inner={inner} go={navigate}/> :
          settingsPage === 'tokens' ? <Usage project={project} version={version+listVersion} providers={accounts?.data?.providers || []} accounts={accounts?.data?.accounts || []}/> :
          settingsPage === 'permissions' ? <PermissionSettings projects={projects?.data || []} at={{...living(chat) ?? start, repo}} inner={inner} go={navigate}/> :
          settingsPage === 'memory' ? <MemorySettings version={settingsVersion} open={/^#text-(.+)/.exec(hash)?.[1] ?? ''} projects={projects?.data || []} start={repo} go={navigate}
            talk={async (repo, text) => { chooseRepo(repo); (await openNew(repo)).add(text) }}/> :
          settingsPage === 'tools' ? <>{!/^#text-/.test(hash) && <McpSettings version={settingsVersion} open={hash}/>}
            <SkillSettings version={settingsVersion} open={/^#text-(.+)/.exec(hash)?.[1] ?? ''} go={navigate} talk={async words => (await openNew(repo)).add(words)}/></> :
          settingsPage === 'alerts' ? <AlertSettings inner={inner} go={navigate}/> :
          settingsPage === 'app' ? <AppSettings inner={inner} problems={problems?.data} go={navigate}/> :
          settingsPage === 'storage' ? <StorageSettings projects={projects?.data || []} problems={problems?.data} archive={archive} go={navigate}/> :
          settingsPage === 'screen' && <ScreenSettings inner={inner} go={navigate}/>}
      </Guard></SettingsModal>}
      {over && <Guard name={over === 'keys' || over === 'guide' ? say('도움말') : say('찾기')} of={over} close={() => setOver('')}><Suspense fallback={null}>{over === 'keys' || over === 'guide' ? <Help tab={over} choose={setOver} ask={ask} close={() => setOver('')}/> :
        over === 'projects' ? <Projects projects={projects?.data || []} chosen={project} none={{name: say('모든 프로젝트'), icon: 'folders'}} pick={selectProject} close={() => setOver('')}/> :
        <Find start={over} conversations={convList} live={attention} here={living(chat)?.playground ? '' : repo} openAt={openAt} tasks={scoped} every={allTasks} projects={projects?.data || []} repo={living(chat)?.folder ?? chat?.project ?? ''} openFile={path => navigate(panelPath(conv, 'file', {path}))} close={() => setOver('')} navigate={navigate}/>}</Suspense></Guard>}
      {!phone && layout && <Guard name={say('최근에 본 대화')}><Recent here={now ? '' : route.side} exists={exists} about={about} project={projectOf} go={navigate}/></Guard>}
      {voiceDocked && <VoiceBar navigate={navigate} voice={voice} end={endVoice} inert={drawer}/> }
      <Tips/>
      {rows.over}
      <PointMenu/>
      <Going/>
      <UpdateQuestion/>
    </div>
    <Toast/>
  </Rows></Leads></Providers></PreferencesContext></Theme></InternationalizationProvider>
}

function LoginCheck() {
  const notice = useSyncExternalStore(onLoginChange, loginNotice)
  const box = useRef<HTMLDialogElement>(null)
  useLayoutEffect(() => {
    const dialog = box.current
    if (!dialog) return
    dialog.showModal()
    return () => dialog.close()
  }, [!!notice])
  if (!notice) return null
  return <dialog className="login-required" ref={box} aria-label={say('연결#상태')} onCancel={event => event.preventDefault()}>
    <div className="banner" role="alert"><b>{say('연결#상태')}</b><span className="bt">{notice.message}</span></div>
    {!notice.checking && <>{hasUnsavedDraft() && <p>{unsaved}</p>}<button className="btn primary" onClick={() => void checkLogin()}>{say('다시 확인')}</button></>}
  </dialog>
}

function Console() {
  useDesktop()
  const desktop = inApp()
  return <><Guard name="Theora" page={words => <>{desktop && <TitleBar/>}<main className="login-required">{words}</main></>}><App desktop={desktop}/></Guard><LoginCheck/></>
}
createRoot(document.getElementById('root')!).render(<Console/>)
