import { useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { useActions } from './actions'
import { conversationEndpoint, panelPath, request } from './api'
import type { Put } from './Canvas'
import type { SideQuestion } from './conversation'
import { findInTree } from './FileTree'
import { readPage, settle } from './page'
import { ownPath } from './ownPages'
import { closePage, openPage, pagePath, type PageState } from './pages'
import { addressFor, itemOf, keyOf, readScreen } from './route'
import { addItem, addTab, change, inUse, itemsOf, lower, moveItem, placeOf, show, shownTab, swapItem, sweep, tall, underOf, type Layout, type Look } from './tabs'
import { openMenu, type Line } from './PointMenu'
import type { usePreferences } from './preferences'
import { busy, commandText, typeInto, type Run, type Typed } from './typing'
import { say } from './text'
import { toast, toastFailure } from './Toast'
import { forgetTop } from './useScrolled'
import type { Shell, Shells, Terminals } from './useShells'
import type { ShutItem } from './useTabs'

/** What a side tells the window of itself. */
export interface Stance {
  /** What it shows has been read, and its files are on this computer. */
  ready: boolean; here: boolean
  /** What opens beside it by itself, as the panel keeps it, empty for nothing. */
  first: string
  /** The request that waits for an answer, and what of it the panel can show. */
  waiting?: string; card?: {id: string; title: string}
  /** The address of what the person has to see to: a plan that waits for an answer, or a page that the assistant handed over. */
  due?: string
  /** What the assistant put on the canvas last, for the person to look at. */
  put?: Put
  /** The steps left to do. */
  todo: number
  /** The number of the pull request of its branch, 0 while one can be made. */
  pull?: number
  shells?: Shells
  /** Its pages of the browser. */
  pages?: PageState[]
  /** Its questions on the side, and why no other can be asked. */
  sides: SideQuestion[]; barred: string
}

/** What is open takes the focus, but not from under a finger: a phone would bring up its keys. Without `item` it is the one in front. */
export function focusPanel(item?: string) {
  if (matchMedia('(pointer: coarse)').matches) return
  requestAnimationFrame(() => {
    const shown = [...document.querySelectorAll<HTMLElement>('.panel:not([inert]) .panel-view:not([hidden])')], box = shown.find(view => view.dataset.item === (item && keyOf(item))) ?? shown[0]
    if (box && !box.contains(document.activeElement)) (box.querySelector<HTMLElement>('.term textarea, .side-box textarea, .page-hole, .nrow') ?? box).focus({preventScroll: true})
  })
}

const onResize = (tell: () => void) => { window.addEventListener('resize', tell); return () => window.removeEventListener('resize', tell) }
const isView = (item: string, view: string) => item.split('?')[0] === view

/** The panel beside the sides of the tab in sight: what is open in it, and what a person does with that. */
export function usePanel({layout, now, phone, zen, plain, unhide, stances, preferences, move, remember}: {
  layout: Layout; now: boolean; phone: boolean
  /** The person keeps to the conversation alone, and the ways back: to all of the tab, and only to the panel beside it. */
  zen: boolean; plain: () => void; unhide: () => void
  stances: Record<string, Stance>; preferences: ReturnType<typeof usePreferences>; move: (next: Layout) => void; remember: (...closed: ShutItem[]) => void
}) {
  const tab = shownTab(layout), {sides, on, panel} = tab, side = sides[on], one = !sides[1], conv = readScreen(side).conversation
  // Cards the person moved away from. In memory only and never pruned: a handful of short ids per page session.
  const [dismissed, setDismissed] = useState(() => new Set<string>())
  const cards = sides.flatMap(side => { const {card} = stances[side] ?? {}; return card ? [{...card, side, key: side + '#' + card.id}] : [] })
  const card = cards.find(({id, key}) => panel?.card === key || one && !phone && !dismissed.has(id))
  // What the assistant put on the canvas of each conversation that was in sight, as far as it came here, and what of it stands in front by itself. `left`: the person
  // closed that or turned to something else. It is never kept in the layout before they do, so the panel beside another conversation stays as they left it.
  const [came, setCame] = useState<Record<string, {id: number; item: string; left?: boolean}>>({}), news = one && !phone && came[side]?.item || ''
  // Until the person opens or closes something, what belongs beside the one conversation is there by itself.
  const first = panel?.open === undefined && one && (!phone || !conv) ? stances[side]?.first ?? '' : ''
  const own = [first, news].filter(Boolean), shown = own.reduce((tab, at) => show(tab, {open: true, at, card: panel?.card}), tab)
  useSyncExternalStore(onResize, tall)
  const under = !!shown.panel?.open, open = under || !!card, at = under ? shown.panel!.at : '', low = underOf(shown), items = itemsOf(shown).filter(item => item !== low)
  const inFront = under && !card && !zen

  /** The layout, where what opened by itself is kept like the rest: the person is about to change it, and going back shows it again. */
  function held() {
    const layout = readPage().layout!
    if (!own.length || shownTab(layout) !== tab) return layout
    settle({...layout, tabs: layout.tabs.with(layout.at, shown)})
    leave()
    return readPage().layout!
  }
  function leave() { if (news) setCame(all => ({...all, [side]: {...all[side], item: '', left: true}})) }
  function turn(how: Partial<Look>) {
    move(change(held(), how))
    if (how.open || how.card) unhide()
    if (how.open) focusPanel(how.at)
  }
  /** Shows one while the person goes on where they are. */
  function put(item: string) {
    move(change(held(), {open: true, at: item}))
    unhide()
  }
  /** A card that waits in what the person leaves, or that they put something else over, does not come back by itself. */
  function left(next: Layout) {
    const layout = readPage().layout!, was = shownTab(layout), is = shownTab(next)
    const covered = next.at === layout.at && is.on === was.on && is.panel !== was.panel
    const gone = was.sides.flatMap((side, j) => {
      const {waiting} = stances[side] ?? {}
      return waiting && (!placeOf(next, side) || j === was.on && covered && is.panel?.card !== side + '#' + waiting) ? [waiting] : []
    })
    if (gone.length) setDismissed(was => new Set([...was, ...gone]))
  }
  function toggle() {
    if (zen && open) return plain()
    if (open) return turn({open: false})
    const {first} = stances[side] ?? {}, waits = cards.find(card => card.side === side)
    turn(items.length ? {open: true} : first ? {open: true, at: first} : waits ? {card: waits.key} : {open: true, at: ''})
  }
  /** A view in front already closes the panel, as the same key opened it. */
  const view = (name: string) => conv && (() => inFront && isView(at, name) ? toggle() : turn({open: true, at: [low, ...items].find(item => isView(item, name)) ?? name}))

  const isFile = (item: string) => { const {conversation, view} = readScreen(item); return view === 'file' && conversation === conv }
  /** Goes to the file that was opened last, or else to the tree alone. */
  const toFiles = () => { if (!inFront || !isFile(at)) turn({open: true, at: [...items, low].findLast(isFile) ?? panelPath(conv, 'file')}) }
  /** The same, and to the box that finds files. */
  function openFiles() {
    findInTree()
    toFiles()
  }
  /** Shows a file in the place of another: one the person chose, or the one the model reads. */
  function swap(item: string, path: string, line = 0, chosen = true) {
    const to = panelPath(readScreen(item).conversation, 'file', {path, line}), there = [low, ...items].some(other => other !== item && keyOf(other) === keyOf(to))
    forgetTop(to)
    const next = there ? change(held(), {open: true, at: to}) : swapItem(held(), item, to)
    if (chosen) move(next); else settle(next)
  }

  const shellOf = (item: string): Shell | undefined => { const {side, shell} = readScreen(item); return stances[side]?.shells?.shells.find(s => s.n === shell) }
  /** What its × says before the second press, where closing would end what a shell runs. */
  const sureOf = (item: string) => { const shell = shellOf(item); return !shell || shell.end ? '' : shell.running ? say('도는 중 · 닫기') : shell.hidden ? say('정말 닫기') : '' }
  const isShell = (item: string) => { const {conversation, shell} = readScreen(item); return !!shell && conversation === conv }
  const used = useRef(''), opening = useRef(false)
  if (isShell(at)) used.current = at
  else if (isShell(low)) used.current = low
  const terminalPath = (n: number, run: string) => panelPath(conv, 'terminal', {shell: n, run})
  const {shell: kind, shells: kinds, save} = preferences
  /** The shells of this computer. The one the person takes is also the next new one. */
  const shellLines = (open: (kind: string) => void): Line[] => kinds.map(({id, name}) => ({name, icon: 'term', chosen: id === (kind || kinds[0].id), run: async () => { await save({shell: id}); open(id) }}))
  const make = (shell = kind) => request<{n: number; run: string; hidden: boolean}>(conversationEndpoint(conv) + '/terminals', {cols: 100, rows: 30, shell})
  const lastShell = () => [low, ...items].find(item => item === used.current) ?? items.findLast(isShell)
  /** Opens a new shell with a command in it, or without one goes to a shell that still lives. Tells whether it opened. */
  async function openTerminal(fresh: boolean, shell = kind, typed?: Typed) {
    if (opening.current) return false
    opening.current = true
    try {
      const list = fresh ? undefined : await request<Terminals>(conversationEndpoint(conv) + '/terminals'), live = list?.tabs.find(s => !s.end)
      if (!live && shell && kinds.length && !kinds.some(k => k.id === shell)) {
        toastFailure(new Error(say('고른 셸을 찾지 못했습니다. 다른 셸을 고르세요')))
        // One to run stays in the message box.
        openMenu(say('셸 고르기'), {x: innerWidth / 2 - 110, y: innerHeight / 3}, [shellLines(id => void openTerminal(true, id, typed?.run ? undefined : typed))])
        return false
      }
      const {n, run, hidden} = live ? {n: live.n, run: list!.run} : await make(shell), item = terminalPath(n, run)
      give(item, typed, hidden)
      return true
    } catch (e) { toastFailure(e); return false }
    finally { opening.current = false }
  }
  /** Goes to a shell with what it gets to type. */
  function give(item: string, typed?: Typed, hidden = false) {
    const runs = typed?.run && !hidden
    // It could be typed into a program that runs there, unseen from here.
    if (typed) typeInto(readScreen(item), runs || !typed.run ? typed : {command: typed.command, told: say('도는 것을 알 수 없는 셸이라 넣기만 했습니다')})
    if (inUse(readPage().layout!) !== side) return
    if (runs) put(item); else turn({open: true, at: item})
  }
  /** Runs a command of the person's in the shell they were in last, or in a new one while something runs there. */
  async function runCommand(text: string, from: Run) {
    const elsewhere = async () => { if (!await openTerminal(true, kind, typed)) from.back() }, typed: Typed = {command: commandText(text), run: {...from, elsewhere}}
    try {
      const {tabs, run} = await request<Terminals>(conversationEndpoint(conv) + '/terminals'), last = lastShell(), at = last && readScreen(last)
      const shell = at ? tabs.find(s => at.run === run && s.n === at.shell) : tabs.findLast(s => !s.end), item = shell && terminalPath(shell.n, run)
      if (!item || shell.end || shell.running || busy(readScreen(item))) return void elsewhere()
      give(item, typed, shell.hidden)
    } catch (e) { toastFailure(e); from.back() }
  }
  /** Goes to the shell the person was in last. */
  function toTerminal() {
    const last = lastShell()
    if (inFront && isShell(at)) toggle()
    else if (last) turn({open: true, at: last})
    else void openTerminal(false)
  }
  /** Puts a command in the shell the person was in last, or in a new one while something runs there. Running it is left to the person. */
  function putCommand(text: string) {
    const last = lastShell(), shell = last && shellOf(last), command = commandText(text)
    if (!last || !shell || shell.end || shell.running) return void openTerminal(true, kind, {command})
    give(last, {command})
  }
  /** Goes to the page the person was at last, or to one without an address yet. */
  function toPage() {
    const isPage = (item: string) => { const {conversation, view} = readScreen(item); return view === 'web' && conversation === conv }
    if (inFront && isPage(at)) toggle()
    else turn({open: true, at: [...items, low].findLast(isPage) ?? panelPath(conv, 'web')})
  }
  const [naming, setNaming] = useState('')
  const shellAt = (item: string, query?: Record<string, string>) => { const {conversation, shell, run} = readScreen(item); return conversationEndpoint(conversation) + '/terminals/' + shell + '?' + new URLSearchParams({run, ...query}) }
  const end = (item: string, anyway = false) => request(shellAt(item, anyway ? {anyway: '1'} : {}), undefined, undefined, 'DELETE')
  /** A new shell in the place of one that ended. */
  async function restart(item: string) {
    try {
      const {n, run} = await make(shellOf(item)?.shell)
      settle(swapItem(readPage().layout!, item, terminalPath(n, run)))
      await end(item)
    } catch (e) { toastFailure(e) }
  }
  const endSide = (chat: string, closed: boolean) => request(conversationEndpoint(chat) + '/side', {closed}, undefined, 'PUT')
  /** Opens again what was closed, where it was. */
  async function reopen({address, before}: ShutItem) {
    const {chat, view, own, url, conversation} = readScreen(address)
    try {
      if (chat) await endSide(chat, false)
      if (view === 'web' && url) address = own ? ownPath(conversation, url) : pagePath(conversation, await openPage(conversation, url))
    } catch (e) { return toastFailure(e) }
    const next = addTab(held(), address)
    move(before && shownTab(next).panel!.items.includes(before) ? moveItem(next, itemOf(address), before) : next)
    focusPanel()
  }
  /** Closes what is open. A shell ends with its tab, and so does a question on the side after a while. */
  async function close(...these: string[]) {
    const gone: string[] = []
    await Promise.all(these.map(async item => {
      const shell = shellOf(item), {chat, page, conversation} = readScreen(item)
      // What the person was told runs in it ends with it. Of anything else the server tells first.
      try { if (shell) await end(item, !!sureOf(item)); if (chat) await endSide(chat, true); if (page) await closePage(conversation, page); gone.push(item) }
      catch (e) { toastFailure(e) }
    }))
    const layout = held(), items = shownTab(layout).panel?.items ?? [], within = !!document.activeElement?.closest('.panel')
    const shut = gone.filter(item => !readScreen(item).shell).map(item => ({address: addressFor(item, side), before: items[items.indexOf(item) + 1]})), asked = shut.filter(({address}) => readScreen(address).chat)
    remember(...shut)
    const swept = sweep(layout, item => gone.includes(item))
    // The person had the panel shut before this came by itself.
    settle(panel?.open === false && news && gone.includes(news) ? change(swept, {open: false}) : swept)
    if (asked.length) toast(say('곁질문을 닫았습니다. 10분 뒤에 지웁니다'), async () => { for (const one of asked) await reopen(one) })
    if (within) focusPanel()
  }
  /** Closes one unless its shell still runs something, which only its own button does. */
  function tryClose(item: string) {
    const shell = shellOf(item)
    if (shell?.running) toast(say('도는 중이라 닫지 않았습니다. ×를 두 번 누르면 끝냅니다 · {name}', {name: shell.running}))
    else if (sureOf(item)) toast(say('안에서 도는 것이 보이지 않아 닫지 않았습니다. ×를 두 번 누르면 끝냅니다 · {name}', {name: shell!.name}))
    else void close(item)
  }
  /** Closes the part of the panel that has the focus. */
  const front = () => low && document.activeElement?.closest('.half.low') ? tryClose(low) : card ? turn({}) : at ? tryClose(at) : turn({open: items.length > 0})
  function step(by: number) {
    const i = items.indexOf(at)
    if (items.length) turn({open: true, at: items[i < 0 ? by < 0 ? items.length - 1 : 0 : (i + by + items.length) % items.length]})
  }
  // What the person has to see to comes to the front beside the one conversation, once: what they put there after it stays.
  const [offered] = useState(() => new Set<string>()), due = one && !phone ? stances[side]?.due ?? '' : ''
  useEffect(() => {
    // A page is still the same one when it goes elsewhere.
    const what = readScreen(due).page || due, layout = readPage().layout!
    if (!due || offered.has(what)) return
    offered.add(what)
    settle(change(news ? change(layout, {open: true, at: news}) : layout, {open: true, at: due}))
    leave()
  }, [due, offered])
  // What the assistant puts on the canvas does too, until the person leaves it: then nothing more does before they say something again.
  useEffect(() => {
    const {ready, put} = stances[side] ?? {}, was = came[side]
    if (!ready || was && (!put || put.id <= was.id)) return
    const note = (item = '', left = false) => setCame(all => ({...all, [side]: {id: put?.id ?? 0, item, left}}))
    // What was there before this window showed the conversation is news only to who has not seen it.
    if (!put || !was && put.seen || !one || phone) return note(was?.item, was?.left)
    if (was?.left && put.since <= was.id) return note('', true)
    // It waits behind what the person uses or has to see to.
    const {open, at: front = ''} = shownTab(readPage().layout!).panel ?? {}
    if (!document.activeElement?.closest('.panel:not([inert])') && !(due && open && keyOf(front) === keyOf(due))) return note(put.item)
    if (![low, ...items].some(item => keyOf(item) === keyOf(put.item))) settle(addItem(held(), put.item, front, false))
    note(was?.item)
  }, [side, stances, one, phone])
  // An answered request leaves nothing over the panel to come back to.
  useEffect(() => {
    const [of, id] = panel?.card?.split('#') ?? [], stance = of && stances[of]
    if (stance && stance.ready && stance.waiting !== id) settle(change(readPage().layout!, {}))
  }, [panel?.card, stances])
  /** Opens a question that is not asked yet, or goes on in the one in front. */
  function question() {
    const {barred} = stances[side] ?? {}, box = inFront && readScreen(at).view === 'side' && document.querySelector<HTMLElement>('.panel .side-box textarea')
    if (box && box !== document.activeElement) box.focus()
    else if (barred) toast(barred)
    else turn({open: true, at: panelPath(conv, 'side')})
  }
  useActions(now ? {} : {
    question: conv && question,
    panel: (conv || own.length > 0 || open || stances[side]?.first) && toggle,
    agents: view('agents'), changes: view('changes'), canvas: view('canvas'), todos: view('todos'), time: view('time'), pr: view('pr'), github: view('github'), browser: conv && toPage,
    files: conv && (() => inFront && isFile(at) ? toggle() : openFiles()), findText: conv && openFiles,
    terminal: conv && toTerminal, toggleTerminal: conv && toTerminal, newTerminal: conv && (() => void openTerminal(true)),
    renameTerminal: under && lastShell() && (() => { const tab = document.activeElement?.closest<HTMLElement>('.otab.shell'); setNaming(tab ? items[Number(tab.dataset.item)] : lastShell()!) }),
    newItem: conv && (() => turn({open: true, at: ''})), nextItem: open && (() => step(1)), prevItem: open && (() => step(-1)),
  })
  return {
    tab: shown, open, under, card, items, at, low, held, left, toggle, turn, close, reopen, tryClose, closeFront: front, shellOf, sureOf, swap, toFiles, shellLines,
    shells: {open: (kind: string) => void openTerminal(true, kind), put: putCommand, rename: setNaming, restart: (item: string) => void restart(item)},
    runCommand,
    /** The shell that gets a name. */
    naming, name: (item: string, name: string) => request(shellAt(item), {name}, undefined, 'PUT'),
    /** Whether the person can choose what to open: only what belongs to a conversation can be. */
    offers: !!conv,
    lost: (gone: (item: string) => boolean) => {
      const {layout} = readPage()
      if (layout?.tabs.some(tab => tab.panel?.items.some(gone))) settle(sweep(layout, gone))
    },
    /** Puts something else in the place of what is open. */
    put: (item: string, to: string) => settle(swapItem(held(), item, to)),
    /** Puts in a page that one which is open here opened: in front if that one is in sight. One of the model stays behind. */
    follow(to: string, from?: string) {
      const {layout} = readPage(), {items = [], at: front, under, open} = layout ? shownTab(layout).panel ?? {} : {}, by = items.find(item => { const {page, own} = readScreen(item); return (page || own) === from })
      if (by || from === 'model' && items.length) settle(addItem(by ? held() : layout!, to, by ?? items.at(-1)!, !!by && !!open && (front === by || under === by)))
    },
    /** Puts one under what is in front, or back in front. */
    lower(item: string, down: boolean) {
      settle(lower(held(), item, down))
      focusPanel(item)
      if (down && !tall()) toast(say('창이 낮아 위 칸만 보입니다. 높이면 함께 보입니다'))
    },
    order: (item: string, before?: string) => settle(moveItem(held(), item, before)),
  }
}
