import { useContext, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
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
import type { Screen } from './route'
import { rowOf } from './RowMenu'
import { canWait, isIdle, type useRows } from './rows'
import { Keep, SidePanel } from './SidePanel'
import type { Look } from './tabs'
import { say } from './text'
import { toastFailure } from './Toast'
import { useChat } from './useChat'
import { useRead } from './useRead'
import type { Stance } from './usePanel'
import { useSeen } from './useSeen'
import { useShells } from './useShells'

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

/** What the panel shows of a side, if it shows anything of it. */
export interface Front {
  /** The panel is open, with something of this side in front, the page that lists what this side can open, or its card. */
  open: boolean; front?: Screen; choosing: boolean; card: boolean
  /** The shells and commands of this side that are open in it. */
  shells: string[]
}

interface SideProps {
  around: Around; route: Screen; draft: Draft; pane: PaneProps
  panel: Front
  /** The folder a new conversation starts in, unless another was chosen for it. */
  repo: string; selectRepo: (repo: string) => void
  finding?: Finding; setFinding: (finding?: Finding) => void
  /** Grows each time the person asks to go to the same place again. */
  jump: number; jumpAgain: () => void
  /** Where the panel's content goes. */
  slot: HTMLElement | null
  /** Opens the request that waits in the panel, or a new shell in the place of one that ended. */
  openCard: (id: string) => void; restart: (shell: string) => void
  /** Goes to an address from this side. */
  navigate: (path: string, how?: Partial<Look>, replace?: boolean) => void
  /** Takes out of the panel what is gone. */
  lost: (gone: (item: string) => boolean) => void
  tell: (side: string, stance?: Stance) => void
}

/** A conversation, a new one or a Task without one, with all that is read for it and the panel's content. */
export function Side({around, route, draft, pane, panel, repo, selectRepo, finding, setFinding, jump, jumpAgain, slot, openCard, restart, navigate, lost, tell}: SideProps) {
  const {phone, now, tasks: allTasks, attention, rows} = around, used = !useContext(Under)
  const conv = route.conversation
  const root = useRef<HTMLElement>(null)
  const {view, error, live, commandOutput, refresh: refreshChat, version, agentsVersion, terminalsVersion} = useChat(conv)
  const {front, choosing} = panel, openTask = front?.id ?? ''
  const listedState = allTasks.find(t => t.id === openTask)?.display_status
  const detail = useRead<Detail>(openTask ? taskEndpoint(openTask) : '', JSON.stringify([around.detailVersion, listedState]), undefined, true)
  const lastDetail = useRef<Detail | undefined>(undefined)
  useLayoutEffect(() => { if (detail?.data) lastDetail.current = detail.data }, [detail?.data])
  const panelDetail = detail?.error ? undefined : detail?.data || (lastDetail.current?.summary.id === openTask ? lastDetail.current : undefined)
  // Without a conversation the side itself is a Task.
  const selected = allTasks.find(t => t.id === route.id) ?? (detail?.data?.summary.id === route.id ? detail.data.summary : undefined)
  const tasks = view ? view.tasks.map(t => allTasks.find(row => row.id === t.id) || t) : selected ? [selected] : []
  // An archived Task opens only when the person picks it: opening restores it. The one that opened by itself stays while others start and end.
  const defaultTask = useRef('')
  if (!tasks.some(t => t.id === defaultTask.current && !t.archived)) defaultTask.current = (tasks.find(isRunning) || tasks.findLast(t => !t.archived))?.id ?? ''
  const shells = useShells(conv, panel.open && (choosing || panel.shells.length > 0), version + '/' + terminalsVersion, panel.shells, lost)
  const [card, setCard] = useState<CardContent>()
  const todo = view?.todos.filter(t => t.status !== 'done').length ?? 0
  const stance: Stance = {ready: !!view, here: !!view?.can_reveal, first: !conv ? route.id && route.path : defaultTask.current ? taskPath(defaultTask.current, conv) : view?.todos.length ? 'todos' : '',
    waiting: view?.pending?.id, card: card && {id: card.id, title: card.title}, todo, shells}
  const told = JSON.stringify(stance)
  useLayoutEffect(() => {
    tell(route.side, JSON.parse(told))
    return () => tell(route.side)
  }, [route.side, told])

  function openFile(path: string, line = 0, to = 0) { navigate(panelPath(conv, 'file', {path, line, to})) }
  const window = useContext(Leads), go = (address: string, apart: boolean) => apart ? window.go(address, true) : navigate(address)
  const files = view && {conversation: conv, here: view.can_reveal, open: openFile}, leads = useLeads({go, files})
  // What a Task says of its files is looked up in the folder of the conversation, so only when both are of one project.
  const panelLeads = useLeads({go, files: openTask && allTasks.find(t => t.id === openTask)?.repo !== view?.repo ? undefined : files})
  function openComment(c: PanelComment) {
    if (c.canvas) return navigate(panelPath(conv, 'canvas', {frame: c.canvas}))
    if (c.turn) navigate(panelPath(conv, 'changes', {turn: c.turn === 'all' ? '' : c.turn, path: c.path, line: c.line, old: c.deleted ? 1 : 0}))
    else openFile(c.path, c.line)
  }
  const [canvasError, setCanvasError] = useState('')
  const visualActions: VisualActions = {
    open: v => navigate(panelPath(conv, 'visual', {id: v.id, name: v.title})),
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
  const mine = panel.open && (!!front || choosing || panel.card)
  useSeen(around.visible && used ? [!(phone && (panel.open || around.drawer)) && !around.big && view?.id, openTask && !panel.card && !around.zen && openTask] : [], attention, around.seenError)
  const [panelMounted, setPanelMounted] = useState(mine)
  useEffect(() => {
    if (panel.open) return setPanelMounted(mine)
    const timer = setTimeout(() => setPanelMounted(false), matchMedia('(prefers-reduced-motion: reduce)').matches ? 0 : 240)
    return () => clearTimeout(timer)
  }, [panel.open, mine])
  const refresh = () => { around.refresh(); refreshChat() }
  // A file or the changes are read again only when the conversation may have changed files:
  // a tool call that can write, a turn ending, or the turn backups changing (a restore).
  const filesVersion = JSON.stringify([view?.items.findLast(i => i.calls?.some(c => ['edit', 'shell', 'mcp'].includes(c.kind)))?.id, view?.status, view?.turns.length, view?.turns.at(-1)?.seq])
  function jumpToWord(seq: number, fromTodos = false) {
    jumpAgain()
    // Going from word to word is one step back.
    navigate(route.side + '#word-' + seq, fromTodos && phone ? {open: false} : undefined, !fromTodos && route.hash.startsWith('#word-'))
  }
  // The agent graph moves the chat: to its end, or to the tool call a reading model served. A phone sheet closes to show it.
  function toChat(call?: number) {
    if (call) jumpAgain()
    navigate(route.side + (call ? '#call-' + call : ''), phone ? {open: false} : undefined)
    around.plain()
    const box = root.current?.querySelector('.chat')
    if (!call && box) box.scrollTop = box.scrollHeight
  }
  const start = useSyncExternalStore(draft.subscribe, () => draft.read().start)
  const title = around.conversations.find(c => c.id === conv)?.title || view?.title || conv
  const item = around.items.find(i => i.id === (conv || route.id))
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
  })
  const failed = error || detail?.error
  const unknown = around.listed && !(conv ? around.conversations : allTasks).some(i => i.id === (conv || route.id))
  return <Pane {...pane} ref={root}>
    {canvasError && <ErrorBand stage={say('캔버스에 넣기')} text={canvasError}/>}
    {failed && <div className="banner err" role="alert">{unknown ? say('이 콘솔에 없는 주소입니다') : failed}</div>}
    {conv && !view && !error && <LoadingChat/>}
    {view && <Leads value={leads}><Chat view={view} shown={!pane.hidden && !around.big} news={attention[conv]?.state === 'wait'} finding={finding} setFinding={setFinding} accounts={around.accounts} tasks={tasks} current={panel.card ? '' : openTask} visual={visualActions} open={id => navigate(taskPath(id, conv))}
      filesVersion={filesVersion} navigate={navigate} jumpToWord={jumpToWord}
      commandOutput={commandOutput} stream={live} refresh={refresh} anchor={route.hash} jump={jump} addComment={addComment}/></Leads>}
    {view?.status === 'error' && <div className="ccol err-col"><div><ChatError view={view} accounts={around.accounts} version={around.version} refresh={refresh}/></div></div>}
    {(!conv || view) && (!route.id || selected && !selected.archived || view) && <Composer version={around.version} listVersion={around.listVersion} key={view ? conv : selected?.id || draft.key} view={view} cli={view ? undefined : selected}
      conversations={around.conversations} listed={around.listed} accounts={around.accounts} draft={draft} openComment={openComment}
      projects={around.projects} project={view?.repo || selected?.repo || (start.repo ?? repo)} selectRepo={chosen => { selectRepo(chosen); draft.choose({repo: chosen}) }} navigate={navigate} refresh={refresh} setCard={setCard} openCard={openCard} answered={() => around.answered(route.side)}
      standing={around.big ? attention[conv] : undefined} unfold={around.plain}/>}
    {slot && (mine || panelMounted && !panel.open) && createPortal(<Under value={now}><Leads value={panelLeads}><Guard name={say('패널')} of={[front?.path, panel.card].join()}><Keep open={panel.open}><SidePanel around={around} view={view} tasks={tasks} front={front}
      detail={panelDetail} detailError={detail?.error} card={panel.card ? card : undefined} shells={shells} chatVersion={version} agentsVersion={agentsVersion} filesVersion={filesVersion} commented={commented} addComment={addComment}
      navigate={navigate} openFile={openFile} restart={restart} toChat={toChat} jumpToWord={seq => jumpToWord(seq, true)} toCanvas={visualActions.toCanvas}
      archive={() => around.archive('task', openTask)} refresh={refresh}/></Keep></Guard></Leads></Under>, slot)}
  </Pane>
}
