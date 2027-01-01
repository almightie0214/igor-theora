import { useContext, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore, type ContextType, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { act, Under, useActions } from './actions'
import { conversationEndpoint, conversationPath, errorText, isRunning, panelPath, request, taskEndpoint, taskPath, type AccountList, type Project, type Task } from './api'
import type { Attentions, Item } from './attention'
import { Chat, type CardContent, type VisualActions } from './Chat'
import { ChatError } from './ChatError'
import { lastPut } from './Canvas'
import { useChatModels } from './ChatModel'
import type { Finding } from './ChatFind'
import { commentKey, type PanelComment } from './Code'
import { comparePath, comparedWith } from './compared'
import { changesPath } from './comparison'
import { Composer } from './Composer'
import type { Conversation, NextWord } from './conversation'
import type { Detail } from './detail'
import type { Draft } from './draft'
import { saveChat } from './exportChat'
import { isAbsolute, inProject } from './files'
import { reveal } from './FileTree'
import { Guard } from './Guard'
import { copyLink } from './address'
import { Icon } from './icons'
import { LoadingChat } from './Loading'
import { Leads, openHere, useLeads, type Shells } from './open'
import { inApp } from './Desktop'
import { ownAt, ownPath } from './ownPages'
import { isLocal, openPage, pagePath, readPages, usePages } from './pages'
import { ErrorBand } from './Panel'
import { waitingPlan } from './Plan'
import { Pane, type PaneProps } from './Panes'
import { useFilesChanged } from './projectEvents'
import { useKnownPull } from './pulls'
import { readScreen, type Screen } from './route'
import { rowOf } from './RowMenu'
import { canWait, isIdle, type useRows } from './rows'
import { SidePanel } from './SidePanel'
import { askAbout, noQuestion } from './SideQuestion'
import { Keep } from './PanelBox'
import { PictureComments, type Spot } from './Pin'
import type { Look } from './tabs'
import type { Line } from './PointMenu'
import { say } from './text'
import type { Run } from './typing'
import { toast, toastFailure } from './Toast'
import { useChat } from './useChat'
import { useHere } from './useHere'
import { useRead } from './useRead'
import type { Stance } from './usePanel'
import { forgetTop } from './useScrolled'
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
  /** Opens an empty box for a new conversation in the folder. */
  openNew: (repo: string) => Promise<Draft>
  /** The card of a side has been answered. */
  answered: (side: string) => void
}

/** What the panel shows of a side, if it shows anything of it. */
export interface Front {
  /** The panel is open, with something of this side in front, the page that lists what this side can open, or its card. */
  open: boolean; front?: Screen; choosing: boolean; card: boolean
  /** What of this side stands under the one in front. */
  low?: Screen
  /** The shells and commands of this side that are open in it. */
  shells: string[]
  /** It shows a page of the browser of this side. */
  pages: boolean
  /** Shows the folder tree, beside the file opened last. */
  toFiles: () => void
  opens: Shells; shellLines: (open: (kind: string) => void) => Line[]
  /** Runs a command in a shell of this side. */
  runCommand: (command: string, from: Run) => void
}

interface SideProps {
  around: Around; route: Screen; draft: Draft; pane: PaneProps
  panel: Front
  /** The folder a new conversation starts in, unless another was chosen for it. */
  repo: string; selectRepo: (repo: string) => void
  finding?: Finding; setFinding: (finding?: Finding) => void
  /** Grows each time the person asks to go to the same place again. */
  jump: number; jumpAgain: () => void
  /** Where the panel's content goes, in front and under it. */
  slot: HTMLElement | null; lowSlot: HTMLElement | null
  /** Opens the request that waits in the panel, or a new shell in the place of one that ended. */
  openCard: (id: string) => void
  /** Shows a file in the place of another in the panel: one the person chose, or the one the model reads. */
  swap: (item: string, path: string, line?: number, chosen?: boolean) => void
  /** Goes to an address from this side. */
  navigate: (path: string, how?: Partial<Look>, replace?: boolean) => void
  /** Puts something else in the place of what is open in the panel, and puts in a page that another there opened. */
  put: (item: string, to: string) => void; follow: (to: string, from?: string) => void
  /** Takes out of the panel what is gone. */
  lost: (gone: (item: string) => boolean) => void
  tell: (side: string, stance?: Stance) => void
}

/** Reads a Task that the panel shows. The words of the last answer stay while it is read again. */
function useDetail(id: string, {detailVersion, tasks}: Around): {data?: Detail; error?: string} {
  const read = useRead<Detail>(id ? taskEndpoint(id) : '', JSON.stringify([detailVersion, tasks.find(t => t.id === id)?.display_status]), undefined, true)
  const last = useRef<Detail | undefined>(undefined)
  useLayoutEffect(() => { if (read?.data) last.current = read.data }, [read?.data])
  return read?.error ? {error: read.error} : {data: read?.data || (last.current?.summary.id === id ? last.current : undefined)}
}

/** Draws a part of the panel in its place. While the panel slides shut it keeps showing what it showed last. */
function Part({slot, open, shown, leads, of, children}: {slot: HTMLElement | null; open: boolean; shown: boolean; leads: ContextType<typeof Leads>; of?: string; children: ReactNode}) {
  const [mounted, setMounted] = useState(open && shown)
  useEffect(() => {
    if (open) return setMounted(shown)
    const timer = setTimeout(() => setMounted(false), matchMedia('(prefers-reduced-motion: reduce)').matches ? 0 : 240)
    return () => clearTimeout(timer)
  }, [open, shown])
  return slot && (open ? shown : mounted) && createPortal(<Leads value={leads}><Guard name={say('패널')} of={of}><Keep open={open}>{children}</Keep></Guard></Leads>, slot)
}

/** A conversation, a new one or a Task without one, with all that is read for it and the panel's content. */
export function Side({around, route, draft, pane, panel, repo, selectRepo, finding, setFinding, jump, jumpAgain, slot, lowSlot, openCard, swap, put, follow, navigate, lost, tell}: SideProps) {
  const {phone, now, tasks: allTasks, attention, rows} = around, used = !useContext(Under)
  const conv = route.conversation
  const root = useRef<HTMLElement>(null)
  const {view, error, live, refresh: refreshChat, version, agentsVersion, terminalsVersion, pagesVersion, reviewVersion} = useChat(conv), filesChanged = useFilesChanged(view?.folder ?? '')
  const {front, low, choosing} = panel, openTask = front?.id ?? '', lowTask = low?.id ?? ''
  const detail = useDetail(openTask, around), lowDetail = useDetail(lowTask, around)
  // Without a conversation the side itself is a Task.
  const selected = allTasks.find(t => t.id === route.id) ?? [detail, lowDetail].find(d => d.data?.summary.id === route.id)?.data?.summary
  const tasks = view ? view.tasks.map(t => allTasks.find(row => row.id === t.id) || t) : selected ? [selected] : []
  // An archived Task opens only when the person picks it: opening restores it. The one that opened by itself stays while others start and end.
  const defaultTask = useRef('')
  if (!tasks.some(t => t.id === defaultTask.current && !t.archived)) defaultTask.current = (tasks.find(isRunning) || tasks.findLast(t => !t.archived))?.id ?? ''
  const shells = useShells(conv, panel.open && (choosing || panel.shells.length > 0), version + '/' + terminalsVersion, panel.shells, lost)
  // A page that the assistant handed over is one to look for also while the panel is shut.
  const handed = view?.items.some(it => it.calls?.some(c => c.did === 'handover' && !c.status))
  const pages = usePages(conv, handed || panel.open && (choosing || panel.pages), pagesVersion, closed => lost(item => closed.includes(readScreen(item).page)), page => follow(pagePath(conv, page), page.from))
  const models = useChatModels(around.version), barred = noQuestion(models, view)
  // One closed on another screen leaves this one too. One that was just asked can be missing from a list that was read before.
  const asked = view?.sides.map(({id}) => id).join(), last = useRef<string[]>(undefined)
  useEffect(() => {
    if (asked === undefined) return
    const now = asked.split(','), was = last.current
    last.current = now
    lost(item => { const {conversation, chat} = readScreen(item); return conversation === conv && !!chat && !now.includes(chat) && (!was || was.includes(chat)) })
  }, [asked])
  const [card, setCard] = useState<CardContent>()
  const todo = view?.todos.filter(t => t.status !== 'done').length ?? 0
  const pr = useKnownPull(view?.folder ?? ''), wanting = pages?.pages.find(p => p.wants)
  const stance: Stance = {ready: !!view, here: !!view?.can_reveal, first: !conv ? route.id && route.path : defaultTask.current ? taskPath(defaultTask.current, conv) : view?.todos.length ? 'todos' : '',
    waiting: view?.pending?.id, due: waitingPlan(view) || wanting && pagePath(conv, wanting), put: lastPut(view), card: card && {id: card.id, title: card.title}, todo, pull: pr?.pull?.number ?? (pr?.new && 0), shells, pages: pages?.pages, sides: view?.sides ?? [], barred}
  const told = JSON.stringify(stance)
  useLayoutEffect(() => {
    tell(route.side, JSON.parse(told))
    return () => tell(route.side)
  }, [route.side, told])

  function openFile(path: string, line = 0, to = 0) {
    const address = panelPath(conv, 'file', {path, line, to})
    forgetTop(address)
    navigate(address)
  }
  const window = useContext(Leads), go = (address: string, apart: boolean) => apart ? window.go(address, true) : navigate(address)
  function openFolder(path: string) {
    const named = inProject(path, view!.folder).replace(/[\\/]+$/, '').replaceAll('\\', '/')
    if (!isAbsolute(named)) {
      reveal(view!.folder, named, true)
      panel.toFiles()
    } else if (here) void openHere(conv, path, 'folder')
    else toast(say('프로젝트 밖의 폴더라 볼 수 없습니다'))
  }
  const showPage = (address: string) => {
    if (inApp() && !isLocal(address)) navigate(ownAt(conv, address) ?? ownPath(conv, address))
    else void openPage(conv, address, true).then(page => navigate(pagePath(conv, page)), toastFailure)
  }
  const turnTo = (id: string) => { if (panel.open) readPages(conv).then(({pages}) => { const page = pages.find(p => p.id === id); if (page) navigate(pagePath(conv, page)) }, toastFailure) }
  const here = useHere(view?.can_reveal), files = view && {conversation: conv, repo: view.folder, here, open: openFile, openFolder, page: showPage, turnTo, shells: panel.opens}, leads = useLeads({go, write, files})
  // What a Task says of its files is looked up in the folder of the conversation, so only when that is what the Task changed.
  const filesFor = (task: string) => task && allTasks.find(t => t.id === task)?.repo !== view?.folder ? undefined : files
  const frontLeads = useLeads({go, write, files: filesFor(openTask)}), lowLeads = useLeads({go, write, files: filesFor(lowTask)})
  function openComment(c: PanelComment) {
    if (c.canvas) return navigate(panelPath(conv, 'canvas', {frame: c.canvas}))
    if (c.plan) return navigate(panelPath(conv, 'plan', {id: c.plan}))
    if (c.range) navigate(changesPath(conv, c.range, {path: c.path, line: c.line, to: c.to ?? 0, old: c.deleted ? 1 : 0}))
    else openFile(c.path, c.line, c.to)
  }
  const [canvasError, setCanvasError] = useState('')
  const visualActions: VisualActions = {
    pick: (v, text) => {
      draft.pick(v.title, v.id, text)
      // The box is under the panel there.
      if (phone && panel.open) toast(say('입력창에 붙였습니다'))
    },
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
  const commented = useMemo(() => new Set(comments.flatMap(c => Array.from({length: Math.max(1, (c.to ?? 0) - c.line + 1)}, (_, i) => commentKey({...c, line: c.line + i})))), [comments])
  // Another side comes into use only when the page is drawn again.
  const toBox = () => requestAnimationFrame(() => act('box'))
  /** ask: what the message then says, unless the person has begun one. */
  const addComment = (c: PanelComment, ask = '') => {
    if (!pane.on) pane.use()
    draft.change({comments: [...comments, c], ...ask && !draft.read().words.text.trim() && {text: ask}})
    // The box is under the panel there.
    if (phone && panel.open) toast(say('입력창에 붙였습니다'))
    else toBox()
  }
  function attach(file: File) {
    if (!pane.on) pane.use()
    draft.take([file])
    if (phone && panel.open) toast(say('입력창에 붙였습니다'))
    else toBox()
  }
  async function write(words: string, project?: string) {
    if (project !== undefined) return (await around.openNew(project)).add(words)
    if (!pane.on) pane.use()
    draft.add(words)
    toBox()
    if (phone && panel.open) navigate(route.side, {open: false})
  }
  const take = ({text, apart}: NextWord) => void write(text, apart ? view!.playground ? '' : view!.project : undefined)
  const asking = {barred, ask: (quote = '') => {
    if (barred) return toast(barred)
    if (quote) askAbout(conv, quote)
    navigate(panelPath(conv, 'side'))
  }}
  const onPicture = (picture: string, at: Spot, text: string) => addComment({picture, at, path: '', line: 0, range: '', quote: '', text})
  function mention(name: string) {
    if (!pane.on) pane.use()
    draft.mention(name)
    if (phone) navigate(route.side, {open: false})
    else toBox()
  }
  useSeen(around.visible && used ? [!(phone && (panel.open || around.drawer)) && !around.big && view?.id, openTask && !panel.card && !around.zen && openTask, lowTask && !around.zen && lowTask, !panel.card && !around.zen && front?.chat, !around.zen && low?.chat] : [], attention, around.seenError)
  const refresh = () => { around.refresh(); refreshChat() }
  // A file or the changes are read again only when the conversation may have changed files:
  // a tool call that can write, a turn ending, the turn backups changing (a restore), or a person taking a change back.
  const filesVersion = JSON.stringify([view?.items.findLast(i => i.calls?.some(c => ['edit', 'shell', 'mcp'].includes(c.kind)))?.id, view?.status, view?.turns.length, view?.turns.at(-1)?.seq, filesChanged])
  function jumpTo(place: string, fromTodos = false) {
    jumpAgain()
    // Going from word to word is one step back.
    navigate(route.side + '#' + place, fromTodos && phone ? {open: false} : undefined, !fromTodos && /^#(word|item)-/.test(route.hash))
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
  const failed = error || detail.error, compared = comparedWith(around.conversations, view).length
  const unknown = around.listed && !(conv ? around.conversations : allTasks).some(i => i.id === (conv || route.id))
  const part = (at: Screen | undefined, {data, error}: Partial<ReturnType<typeof useDetail>>, card?: CardContent) => <SidePanel around={around} view={view} tasks={tasks} front={at} low={!!at && at === low}
    detail={data} detailError={error} card={card} shells={shells} pages={pages} chatVersion={version} agentsVersion={agentsVersion} filesVersion={filesVersion} reviewVersion={reviewVersion} commented={commented} addComment={addComment} mention={mention} attach={attach}
    navigate={navigate} openFile={openFile} shellLines={panel.shellLines} swap={swap} put={put} toChat={toChat} jumpToWord={seq => jumpTo('word-' + seq, true)} visual={visualActions}
    archive={() => around.archive('task', at!.id)} archiveChat={() => around.archive('conversation', conv)} refresh={refresh} asking={asking} models={models}/>
  return <Leads value={leads}><PictureComments value={onPicture}><Pane {...pane} ref={root}>
    {canvasError && <ErrorBand stage={say('캔버스에 넣기')} text={canvasError}/>}
    {failed && <div className="banner err" role="alert">{unknown ? say('이 콘솔에 없는 주소입니다') : failed}</div>}
    {conv && !view && !error && <LoadingChat/>}
    {compared > 0 && <button type="button" className="forked-off" onClick={() => navigate(comparePath(view!.worktree!.compared!))}><Icon name="cols"/><span>{say('같은 말을 모델 {n}개에 보냄', {n: compared + 1})} · {say('비교 보기')}</span></button>}
    {view && <Chat view={view} shown={!pane.hidden && !around.big} news={attention[conv]?.state === 'wait'} finding={finding} setFinding={setFinding} accounts={around.accounts} tasks={tasks} current={panel.card ? '' : openTask} visual={visualActions} open={id => navigate(taskPath(id, conv))}
      filesVersion={filesVersion} navigate={navigate} jumpTo={jumpTo}
      live={live} refresh={refresh} anchor={route.hash} jump={jump} addComment={addComment} asking={asking} take={take}/>}
    {view?.status === 'error' && <div className="ccol err-col"><div><ChatError view={view} accounts={around.accounts} version={around.version} refresh={refresh}/></div></div>}
    {(!conv || view) && (!route.id || selected && !selected.archived || view) && <Composer runInShell={panel.runCommand} version={around.version} listVersion={around.listVersion} key={view ? conv : selected?.id || draft.key} view={view} cli={view ? undefined : selected}
      conversations={around.conversations} live={attention} listed={around.listed} accounts={around.accounts} models={models} draft={draft} openComment={openComment}
      projects={around.projects} project={view?.project || selected?.repo || (start.project ?? repo)} selectRepo={chosen => { selectRepo(chosen); draft.choose({project: chosen}) }} navigate={navigate} refresh={refresh} setCard={setCard} openCard={openCard} answered={() => around.answered(route.side)}
      standing={around.big ? attention[conv] : undefined} unfold={around.plain}/>}
    <Under value={now}>
      <Part slot={slot} open={panel.open} shown={!!front || choosing || panel.card} leads={frontLeads} of={[front?.path, panel.card].join()}>{part(front, detail, panel.card ? card : undefined)}</Part>
      <Part slot={lowSlot} open={panel.open} shown={!!low} leads={lowLeads} of={low?.path}>{part(low, lowDetail)}</Part>
    </Under>
  </Pane></PictureComments></Leads>
}
