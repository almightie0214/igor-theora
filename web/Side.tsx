import { useContext, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore, type Ref, type RefObject } from 'react'
import { createPortal } from 'react-dom'
import { Under, useActions } from './actions'
import { conversationEndpoint, conversationPath, errorText, isRunning, panelPath, request, taskEndpoint, taskPath, type AccountList, type Project, type Task } from './api'
import type { Attentions, Item } from './attention'
import { Chat, type CardContent, type VisualActions } from './Chat'
import { ChatError } from './ChatError'
import type { Finding } from './ChatFind'
import { commentKey, type PanelComment } from './Code'
import { Composer } from './Composer'
import type { Conversation } from './conversation'
import type { Detail } from './detail'
import type { Draft } from './draft'
import { saveChat } from './exportChat'
import { Guard } from './Guard'
import { copyLink } from './address'
import { LoadingChat } from './Loading'
import { Leads, useLeads } from './open'
import { ErrorBand } from './Panel'
import { Pane, type PaneProps } from './Panes'
import type { Visual } from './Render'
import type { Route } from './route'
import { rowOf } from './RowMenu'
import { canWait, isIdle, type useRows } from './rows'
import { SidePanel } from './SidePanel'
import { say } from './text'
import { toastFailure } from './Toast'
import { useChat } from './useChat'
import { useRead } from './useRead'
import { useSeen } from './useSeen'
import { conversationViews } from './ViewPicker'

/** What the window has read and can do, for whatever it shows. */
export interface Around {
  desktop: boolean; phone: boolean; drawer: boolean; visible: boolean
  /** The overview lies over the screen. */
  now: boolean
  /** The person keeps to the conversation alone, or has the panel over it. Both are left with `plain`. */
  zen: boolean; big: boolean; plain: () => void; widen: () => void
  items: Item[]; conversations: Conversation[]; tasks: Task[]; projects: Project[]; accounts?: AccountList; attention: Attentions
  /** The conversations and projects have been read. */
  listed: boolean
  version: number; listVersion: number; detailVersion: number; connectionError: string
  rows: ReturnType<typeof useRows>
  refresh: () => void; seenError: (error: string) => void
  archive: (kind: 'task' | 'conversation', id: string) => Promise<void>
  /** The card of a side has been answered. */
  answered: (side: string) => void
}

/** What stays of a conversation while the page lives, also when the window shows another. */
export interface Kept { files: string[]; visuals: Visual[] }

/** What a side tells the window: whether it has the panel open and with which card, and the card that waits for an answer. */
export interface Stance { panel: boolean; card?: string; waiting?: string }

interface SideProps {
  around: Around; route: Route; draft: Draft; pane: PaneProps
  /** Nothing stands beside it in the tab. */
  alone: boolean
  /** The panel shows something of the other side. */
  taken: boolean
  /** The folder a new conversation starts in, unless another was chosen for it. */
  repo: string; selectRepo: (repo: string) => void
  kept: Kept; keep: (change: Partial<Kept>) => void; dismissed: Set<string>
  finding?: Finding; setFinding: (finding?: Finding) => void
  /** Grows each time the person asks to go to the same place again. */
  jump: number; jumpAgain: () => void
  /** Where the panel's content goes, its close button on a phone, and what opened the card there. */
  slot: HTMLElement | null; cardClose: Ref<HTMLButtonElement>; opener: RefObject<HTMLElement | null>
  /** Goes to an address from this side. */
  navigate: (path: string, state?: {panel?: boolean; card?: string}, replace?: boolean) => void
  /** Changes what the panel shows without the person having asked for it. */
  settle: (path: string, state?: {panel?: boolean}) => void
  tell: (stance?: Stance) => void
}

/** A conversation, a new one or a Task without one, with all that is read for it and the panel's content. */
export function Side({around, route, draft, pane, alone, taken, repo, selectRepo, kept, keep, dismissed, finding, setFinding, jump, jumpAgain, slot, cardClose, opener, navigate, settle, tell}: SideProps) {
  const {phone, now, tasks: allTasks, attention, rows} = around, used = !useContext(Under)
  const conv = route.conversation
  const root = useRef<HTMLElement>(null)
  const {view, error, live, commandOutput, refresh: refreshChat, version, agentsVersion, terminalsVersion} = useChat(conv)
  const openTask = route.panel !== false ? route.id : ''
  const listedState = allTasks.find(t => t.id === openTask)?.display_status
  const detail = useRead<Detail>(openTask ? taskEndpoint(openTask) : '', JSON.stringify([around.detailVersion, listedState]), undefined, true)
  const lastDetail = useRef<Detail | undefined>(undefined)
  useLayoutEffect(() => { if (detail?.data) lastDetail.current = detail.data }, [detail?.data])
  const panelDetail = detail?.error ? undefined : detail?.data || (lastDetail.current?.summary.id === route.id ? lastDetail.current : undefined)
  const selected = detail?.data?.summary || allTasks.find(t => t.id === route.id)
  const tasks = view ? view.tasks.map(t => allTasks.find(row => row.id === t.id) || t) : selected ? [selected] : []
  // An archived Task opens only when the person picks it: opening restores it.
  const defaultTask = tasks.find(isRunning) || tasks.findLast(t => !t.archived)
  const [card, setCard] = useState<CardContent>()
  const cardOpen = !!card && (route.card === card.id || alone && !phone && !dismissed.has(card.id))
  const viewOpen = route.panel !== false && (!!route.id || !!route.view || !phone && !!view?.todos.length && !tasks.length)
  const panelOpen = cardOpen || viewOpen
  const openCardId = cardOpen ? card.id : undefined, waiting = view?.pending?.id
  useLayoutEffect(() => tell({panel: panelOpen, card: openCardId, waiting}), [panelOpen, openCardId, waiting])
  useLayoutEffect(() => () => tell(), [])
  // A card that is gone leaves nothing over the panel to come back to.
  useEffect(() => { if (used && view && route.card && route.card !== waiting) settle(route.path, {panel: viewOpen}) }, [used, view, route.card])

  function openCard(id: string) {
    if (cardOpen && card.id === id && !around.zen) return
    if (phone) opener.current = document.activeElement as HTMLElement
    navigate(route.path, {panel: viewOpen, card: id})
  }
  const chooseTask = (id: string) => navigate(id ? taskPath(id, conv) : panelPath(conv, 'todos'))
  // key: a view name, task:<id>, visual:<id> or file:<path>, as ViewPicker gives it.
  function chooseView(key: string) {
    if (key.startsWith('task:')) chooseTask(key.slice(5))
    else if (key.startsWith('visual:')) navigate(panelPath(conv, 'visual', {id: key.slice(7)}))
    else if (key.startsWith('file:')) openFile(key.slice(5))
    else navigate(panelPath(conv, key))
  }
  function openFile(path: string, line = 0, to = 0) { navigate(panelPath(conv, 'file', {path, line, to})) }
  const window = useContext(Leads), go = (address: string, apart: boolean) => apart ? window.go(address, true) : navigate(address)
  const files = view && {conversation: conv, here: view.can_reveal, open: openFile}, leads = useLeads({go, files})
  // What a Task says of its files is looked up in the folder of the conversation, so only when both are of one project.
  const panelLeads = useLeads({go, files: openTask && selected?.repo !== view?.repo ? undefined : files})
  function openComment(c: PanelComment) {
    if (c.canvas) return navigate(panelPath(conv, 'canvas', {frame: c.canvas}))
    if (c.turn) navigate(panelPath(conv, 'changes', {turn: c.turn === 'all' ? '' : c.turn, path: c.path, line: c.line, old: c.deleted ? 1 : 0}))
    else openFile(c.path, c.line)
  }
  function togglePanel() {
    const id = route.id || defaultTask?.id || ''
    if (around.zen && (panelOpen || taken)) return around.plain()
    // A view closes in place so opening the panel again shows it; a Task closes to the conversation.
    if (panelOpen || taken) navigate(route.view ? route.path : route.side, {panel: false})
    else if (route.view) navigate(route.path, {panel: true})
    else if (!id && card && !view?.todos.length) openCard(card.id)
    else chooseTask(id)
  }
  // The terminal takes the focus when it opens. One that was only hidden is asked to.
  function toggleTerminal() {
    if (route.view === 'terminal' && !cardOpen) togglePanel()
    else chooseView('terminal')
    requestAnimationFrame(() => document.querySelector<HTMLElement>('.panel:not([inert]) .term textarea')?.focus())
  }
  useEffect(() => {
    const file = route.view === 'file' && route.file
    if (file && !kept.files.includes(file)) keep({files: [...kept.files, file]})
  }, [route.view, route.file])
  const [canvasError, setCanvasError] = useState('')
  const visualActions: VisualActions = {
    open: v => {
      if (!kept.visuals.some(o => o.id === v.id)) keep({visuals: [...kept.visuals, v]})
      navigate(panelPath(conv, 'visual', {id: v.id}))
    },
    toCanvas: async v => {
      setCanvasError('')
      try { await request(conversationEndpoint(conv) + '/canvas', {visual: v.id}) }
      catch (err) { setCanvasError(errorText(err)); return }
      navigate(panelPath(conv, 'canvas', {frame: v.title.trim()}))
    },
  }
  // Line comments wait above the composer with the rest of the draft until the next words carry them.
  const comments = useSyncExternalStore(draft.subscribe, draft.comments)
  const commented = useMemo(() => new Set(comments.map(commentKey)), [comments])
  const addComment = (c: PanelComment) => {
    if (!pane.on) pane.use()
    draft.change({comments: [...comments, c]})
  }
  // A Task of the conversation opens by itself beside it.
  useEffect(() => {
    if (!now && !phone && view && !route.id && !route.hash && route.panel === undefined && !route.view && defaultTask) settle(taskPath(defaultTask.id, conv))
  }, [view, route, phone, now])
  useSeen(around.visible && used ? [!(phone && (panelOpen || around.drawer)) && !around.big && view?.id, viewOpen && !cardOpen && !around.zen && selected && openTask] : [], attention, around.seenError)
  const [panelMounted, setPanelMounted] = useState(panelOpen)
  useEffect(() => {
    if (panelOpen) { setPanelMounted(true); return }
    const timer = setTimeout(() => setPanelMounted(false), matchMedia('(prefers-reduced-motion: reduce)').matches ? 0 : 240)
    return () => clearTimeout(timer)
  }, [panelOpen])
  const refresh = () => { around.refresh(); refreshChat() }
  // A file or the changes are read again only when the conversation may have changed files:
  // a tool call that can write, a turn ending, or the turn backups changing (a restore).
  const filesVersion = JSON.stringify([view?.items.findLast(i => i.calls?.some(c => ['edit', 'shell', 'mcp'].includes(c.kind)))?.id, view?.status, view?.turns.length, view?.turns.at(-1)?.seq])
  function jumpToWord(seq: number, fromTodos = false) {
    jumpAgain()
    // Going from word to word is one step back.
    navigate(route.side + '#word-' + seq, fromTodos ? {panel: false} : {}, !fromTodos && route.hash.startsWith('#word-'))
  }
  // The agent graph moves the chat: to its end, or to the tool call a reading model served. A phone sheet closes to show it.
  function toChat(call?: number) {
    if (call) jumpAgain()
    navigate(route.side + (call ? '#call-' + call : ''), phone ? {panel: false} : {})
    around.plain()
    const box = root.current?.querySelector('.chat')
    if (!call && box) box.scrollTop = box.scrollHeight
  }
  const start = useSyncExternalStore(draft.subscribe, () => draft.read().start)
  const title = around.conversations.find(c => c.id === conv)?.title || view?.title || conv
  const item = around.items.find(i => i.id === (conv || openTask))
  useActions({
    copyLink: !!view && (() => void copyLink(conversationPath(conv))),
    save: !!view && (() => void saveChat(conv, title).catch(toastFailure)),
    archive: !!view && (!item || isIdle(item)) && (() => void around.archive('conversation', conv).catch(toastFailure)),
    rename: !!view && (() => rows.value.rename(conv, 'title')),
    unsettle: !!item && canWait(item) && (() => void rows.unsettle([item.id]).catch(toastFailure)),
    snooze: !!view && (() => {
      const {right = 120, bottom = 80} = rowOf(conv, 'side')?.getBoundingClientRect() ?? {}
      rows.value.open(conv, 'side', {x: right - 40, y: bottom}, 'snooze')
    }),
    panel: (conv || route.id || panelOpen) && togglePanel, toggleTerminal: !!conv && toggleTerminal,
    ...Object.fromEntries(conversationViews(conv, view).map(({key}) => [key, () => chooseView(key)])),
  })
  const failed = error || detail?.error
  const unknown = around.listed && !(conv ? around.conversations : allTasks).some(i => i.id === (conv || route.id))
  return <Pane {...pane} ref={root}>
    {canvasError && <ErrorBand stage={say('캔버스에 넣기')} text={canvasError}/>}
    {failed && <div className="banner err" role="alert">{unknown ? say('이 콘솔에 없는 주소입니다') : failed}</div>}
    {conv && !view && !error && <LoadingChat/>}
    {view && <Leads value={leads}><Chat view={view} shown={!pane.hidden && !around.big} news={attention[conv]?.state === 'wait'} finding={finding} setFinding={setFinding} accounts={around.accounts} tasks={tasks} current={panelOpen && !cardOpen ? route.id : ''} visual={visualActions} open={chooseTask}
      filesVersion={filesVersion} navigate={navigate} jumpToWord={jumpToWord}
      commandOutput={commandOutput} stream={live} refresh={refresh} anchor={route.hash} jump={jump} addComment={addComment}/></Leads>}
    {view?.status === 'error' && <div className="ccol err-col"><div><ChatError view={view} accounts={around.accounts} version={around.version} refresh={refresh}/></div></div>}
    {(!conv || view) && (!route.id || selected && !selected.archived || view) && <Composer version={around.version} listVersion={around.listVersion} key={view ? conv : selected?.id || draft.key} view={view} cli={view ? undefined : selected}
      conversations={around.conversations} listed={around.listed} accounts={around.accounts} draft={draft} openComment={openComment}
      projects={around.projects} project={view?.repo || selected?.repo || (start.repo ?? repo)} selectRepo={chosen => { selectRepo(chosen); draft.choose({repo: chosen}) }} navigate={navigate} refresh={refresh} setCard={setCard} openCard={openCard} answered={() => around.answered(route.side)}
      standing={around.big ? attention[conv] : undefined} unfold={around.plain}/>}
    {slot && (panelOpen || panelMounted && !taken) && createPortal(<Under value={now}><Leads value={panelLeads}><Guard name={say('패널')} of={[route.path, openCardId].join()}><SidePanel around={around} route={route} view={view} tasks={tasks} files={kept.files} visuals={kept.visuals}
      detail={panelDetail} detailError={detail?.error} open={panelOpen} card={cardOpen ? card : undefined} cardClose={cardClose} under={viewOpen}
      chatVersion={version} agentsVersion={agentsVersion} terminalsVersion={terminalsVersion} filesVersion={filesVersion} commented={commented} addComment={addComment}
      navigate={navigate} choose={chooseView} openFile={openFile} toggle={togglePanel} toChat={toChat} jumpToWord={seq => jumpToWord(seq, true)} toCanvas={visualActions.toCanvas}
      archive={() => around.archive('task', route.id)} refresh={refresh}/></Guard></Leads></Under>, slot)}
  </Pane>
}
