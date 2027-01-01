import { createContext, useContext, useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type MouseEvent } from 'react'
import { act, keyOf } from './actions'
import { conversationEndpoint, conversationPath, isRunning, panelPath, request, taskEndpoint, taskPath } from './api'
import { eraseArchived, moveArchive, withSides } from './Archive'
import type { Item } from './attention'
import { folded } from './compared'
import { send as tellApp } from './Desktop'
import { Erase } from './Erase'
import { Guard } from './Guard'
import { IconButton } from './icons'
import { useLongPress, type Point } from './menu'
import { openOutside } from './open'
import { PickTime } from './When'
import { RowMenu, rowOf, snoozed, type Choice, type Page, type Place, type Placing } from './RowMenu'
import './rows.css'
import { NameBox } from './NameBox'
import { say } from './text'
import { toast, toastFailure } from './Toast'
import { usePicks } from './usePicks'

interface RowsValue {
  open: (id: string, place: Place, at: Point, page?: Page) => void
  /** The row whose menu is open, and the one whose name is being changed. */
  menu?: {id: string; place: Place; at: Point; page?: Page}
  renaming?: {id: string; place: Place}
  rename: (id: string, place: Place) => void
  name: (id: string, title: string) => Promise<unknown>
  named: () => void
  put: (ids: string[], to: Placing) => Promise<unknown>
  /** The rows being picked, and what can be done to all of them. */
  picks: ReturnType<typeof usePicks>; forPicked: Choice[]
}
export const Rows = createContext<RowsValue>({open() {}, rename() {}, name: async () => {}, named() {}, put: async () => {},
  picks: {picking: false, end() {}, rows: [], pick() {}, press: () => false}, forPicked: []})

const isApp = (id: string) => id.startsWith('app-')
/** What was looked at can wait again: the last answer, the error, or how a Task ended. */
export const canWait = ({at, task}: Item) => at.state === 'seen' && !at.until && !!(task ? task.ended_at : at.line)
export const canSettle = ({at}: Item) => at.state === 'wait' && !at.ask && at.kind !== 'late'
/** Nothing of it is at work or waits for an answer: it can be archived. */
export const isIdle = ({at}: Item) => at.state !== 'work' && !at.ask

/** What a row does with a right click, a finger that rests on it, and the keys that open its menu or change its name. */
export function useRow(id: string, place: 'side' | 'now', named: boolean) {
  const {open, rename} = useContext(Rows)
  const press = useLongPress<HTMLElement>((_, x, y) => open(id, place, {x, y}))
  return {
    onPointerDown: press.start, onPointerMove: press.move, onPointerUp: press.cancel, onPointerCancel: press.cancel,
    onContextMenu(e: MouseEvent<HTMLElement>) { if (!(e.target as Element).closest('input')) press.contextMenu(e) },
    onClickCapture(e: MouseEvent) {
      if (!press.suppressClick.current) return
      press.suppressClick.current = false
      e.preventDefault()
      e.stopPropagation()
    },
    onKeyDown(e: KeyboardEvent) {
      press.suppressClick.current = false
      const row = rowOf(id, place)
      if (e.target !== row) return
      if (e.key === 'ContextMenu' || e.shiftKey && e.key === 'F10') {
        e.preventDefault()
        const {left, bottom} = row.getBoundingClientRect()
        open(id, place, {x: left + 40, y: bottom})
      } else if (named && e.key === 'F2') {
        e.preventDefault()
        rename(id, place)
      }
    },
  }
}

/** Opens the menu of a row with the pointer. Fingers press the row itself. */
export function RowButton({id, place}: {id: string; place: 'side' | 'now'}) {
  const {open, menu} = useContext(Rows)
  return <IconButton name="more" label={say('메뉴')} aria-expanded={menu?.id === id && menu.place === place} onClick={e => {
    e.stopPropagation()
    const {left, right, bottom} = e.currentTarget.getBoundingClientRect()
    open(id, place, {x: place === 'side' ? left : right - 216, y: bottom + 4})
  }}/>
}

/** Changes the name of a conversation where it stands. */
export function Rename({id, title, place}: {id: string; title: string; place: Place}) {
  const {name, named} = useContext(Rows)
  return <NameBox name={title} label={say('대화 이름')} save={async next => { if (next) await name(id, next) }} done={back => {
    named()
    if (back) requestAnimationFrame(() => place === 'title' ? act('box') : rowOf(id, place)?.focus())
  }}/>
}

interface Around {
  items: Item[]; desktop: boolean
  /** The conversation and the Task on the screen, unless the overview covers them. */
  shown: string[]
  /** Closes the row that is open in the overview when it is one of these. */
  fold: (ids: string[]) => void
  /** Takes rows off the lists, or puts them back. */
  hide: (ids: string[], on: boolean) => void
  navigate: (path: string) => void; refresh: () => void
  archive: (id: string) => Promise<void>
  /** Hides these and closes what shows one of them. Returns the way back. */
  takeAway: (ids: string[]) => () => void
  /** Opens an address in a tab of its own. Without tabs, as on a phone, there is none. */
  openTab?: (address: string) => void
  openBeside?: (address: string) => void
  /** What the menu of a tab does with the tab, or nothing when it is gone. */
  tabChoices: (id: string) => Choice[] | undefined
}

/** What a person can do to the rows besides opening them, and the menu that offers it. */
export function useRows({items, desktop, shown, fold, hide, navigate, archive, takeAway, refresh, openTab, openBeside, tabChoices}: Around) {
  const [menu, setMenu] = useState<RowsValue['menu']>()
  const [renaming, setRenaming] = useState<RowsValue['renaming']>()
  /** Those the person is asked about, and how many they had picked with the ones that are at work. */
  const [erasing, setErasing] = useState<{rows: Item[]; of: number}>()
  /** The one that is put off until a time the person picks. */
  const [timing, setTiming] = useState('')
  const picks = usePicks(items, shown)
  // An open row would count as looked at right away.
  const settle = (ids: string[]) => { fold(ids); return request('/api/seen', {ids}) }
  const unsettle = (ids: string[]) => {
    fold(ids)
    if (shown.some(id => ids.includes(id))) navigate('/')
    return request('/api/unseen', {ids})
  }
  const put = (ids: string[], to: Placing) => request('/api/places', {ids, ...to}, undefined, 'PUT')
  const bring = (id: string) => request(conversationEndpoint(id) + '/snooze', {until: ''}, undefined, 'PUT')
  async function snooze(id: string, until: string) {
    fold([id])
    await request(conversationEndpoint(id) + '/snooze', {until}, undefined, 'PUT')
    toast(snoozed(until), () => bring(id))
  }
  const halt = ({id, at, chat, task, kids}: Item) => Promise.all(chat && at.kind !== 'task' ? [request(conversationEndpoint(id) + '/interrupt', {})]
    : (task ? [task] : kids).filter(isRunning).map(t => request(taskEndpoint(t.id) + '/stop', {})))
  /** Settles all that only waits to be looked at. */
  async function settleAll(rows: Item[]) {
    const ids = rows.filter(canSettle).map(i => i.id), errors = ids.filter(isApp), rest = ids.filter(id => !isApp(id))
    const left = rows.filter(i => i.at.ask).length
    if (rest.length) await settle(rest)
    else fold(errors)
    hide(errors, true)
    toast(left ? say('{n}개를 확인함으로 바꿨습니다 · 답해야 하는 {left}개는 남겼습니다', {n: ids.length, left}) : say('{n}개를 확인함으로 바꿨습니다', {n: ids.length}), async () => {
      hide(errors, false)
      if (rest.length) await unsettle(rest)
    }, () => errors.forEach(forget))
  }
  async function unsettleAll(rows: Item[]) {
    const ids = rows.filter(canWait).map(i => i.id)
    await unsettle(ids)
    toast(say('{n}개를 확인 필요로 바꿨습니다', {n: ids.length}), () => settle(ids))
  }
  async function haltAll(rows: Item[]) {
    const working = rows.filter(i => i.at.state === 'work')
    await Promise.all(working.map(halt))
    toast(say('{n}개를 멈췄습니다', {n: working.length}))
  }
  /** They are gone from the screen at once. What the server keeps comes back. */
  async function putAway(ids: string[]) {
    fold(ids)
    let back = takeAway(ids)
    const answer = await moveArchive('in', ids).catch(e => { back(); throw e })
    if (answer.done.length < ids.length) {
      back()
      back = takeAway(answer.done)
    }
    return {...answer, back}
  }
  async function archiveAll(rows: Item[]) {
    const ids = rows.filter(i => i.chat).map(i => i.id)
    const {done, sides, error, back} = await putAway(ids), left = ids.length - done.length
    refresh()
    if (error) return toastFailure(error)
    toast(withSides(left ? say('{n}개를 보관했습니다 · 작업 중이거나 답을 기다리는 {left}개는 남겼습니다', {n: done.length, left}) : say('{n}개를 보관했습니다', {n: done.length}), sides), done.length ? async () => {
      const {error} = await moveArchive('out', done)
      refresh()
      back()
      if (error) toastFailure(error)
    } : undefined)
  }
  /** Only what could be archived is deleted, so one that began to work after the person was asked stays. */
  async function eraseAll({rows, of}: {rows: Item[]; of: number}) {
    const ids = rows.map(i => i.id)
    picks.end()
    try {
      const {done, error} = await putAway(ids), left = of - done.length
      if (done.length) await eraseArchived(done)
      if (error) toastFailure(error)
      else toast(left ? say('{n}개를 지웠습니다 · 작업 중이거나 답을 기다리는 {left}개는 남겼습니다', {n: done.length, left}) : say('{n}개를 지웠습니다', {n: done.length}))
    } finally { refresh() }
  }
  function choicesOfPicked(rows: Item[]): Choice[] {
    const all = (run: (rows: Item[]) => Promise<unknown>) => () => { picks.end(); void run(rows).catch(toastFailure) }
    const still = rows.filter(i => i.chat && isIdle(i))
    return [
      rows.some(i => i.at.state === 'work') && {name: say('멈추기'), icon: 'stop', run: all(haltAll)},
      rows.some(canSettle) && {name: say('확인함으로'), icon: 'check', run: all(settleAll)},
      rows.some(canWait) && {name: say('확인 필요로'), icon: 'unread', run: all(unsettleAll)},
      ...rows.some(i => i.chat) ? [
        {name: say('꼬리표'), icon: 'tag', page: 'label'},
        {name: say('보관'), icon: 'archive', run: all(archiveAll)},
        {name: say('지우기'), icon: 'trash', run: () => still.length ? setErasing({rows: still, of: rows.filter(i => i.chat).length}) : toast(say('작업 중이거나 답을 기다리는 대화는 지우지 않습니다'))},
      ] : [],
    ].filter(c => !!c) as Choice[]
  }
  const forPicked = choicesOfPicked(picks.rows)
  const value: RowsValue = {
    menu, open: (id, place, at, page) => setMenu({id, place, at, page}), renaming, rename: (id, place) => setRenaming({id, place}), named: () => setRenaming(undefined),
    name: (id, title) => request(conversationEndpoint(id) + '/title', {title}, undefined, 'PUT'), put, picks, forPicked,
  }
  // The menu of one of several picked rows is for all of them, and so is what the bar opens.
  const many = menu && (menu.place === 'bar' || menu.place !== 'tab' && picks.rows.length > 1 && picks.rows.some(i => i.id === menu.id)) ? picks.rows
    // Those that got the same words are one row.
    : menu?.id.startsWith('compare-') ? folded(items).find(i => i.id === menu.id)?.members ?? [] : undefined
  const tab = menu?.place === 'tab' ? tabChoices(menu.id) : []
  const item = menu && tab && (items.find(i => i.id === menu.id) ?? items.flatMap(i => i.kids).filter(t => t.id === menu.id).map((t): Item => ({id: t.id, title: t.title, repo: t.repo, task: t, kids: [], at: {state: isRunning(t) ? 'work' : 'seen'}}))[0]
    // A tab can hold a new conversation or the archive, which have no row.
    ?? (menu.place === 'tab' ? {id: menu.id, title: say('탭'), repo: '', kids: [], at: {state: 'seen'}} satisfies Item : undefined))
  const stands = many ? many.length > 0 : !!item
  // The menu goes with what it was opened on, and does not come back with it.
  useEffect(() => { if (menu && !stands) setMenu(undefined) }, [menu, stands])
  function choices({id, at, chat, task}: Item, tab: Choice[], sheet: boolean): Choice[][] {
    const alone = items.some(i => i.id === id)
    const state: Choice[] = [
      at.state === 'work' && {name: say('멈추기'), icon: 'stop', run: () => halt(item!)},
      canSettle(item!) && {name: say('확인함으로 바꾸기'), icon: 'check', run: () => isApp(id) ? forget(id) : settle([id])},
      alone && canWait(item!) && {name: say('확인 필요로 바꾸기'), icon: 'unread', run: () => unsettle([id])},
    ].filter(c => !!c) as Choice[]
    const address = task ? taskPath(id, task.origin_conversation) : conversationPath(id)
    const elsewhere = (sheet || menu!.place === 'title' ? [] : [
      openTab && !tab.length && {name: say('새 탭으로 열기'), icon: 'plus', run: () => openTab(address)},
      openBeside && {name: say('나란히 열기'), icon: 'cols', run: () => openBeside(address)},
    ]).filter(c => !!c) as Choice[]
    if (task) return [tab, [...state, {name: say('Task 보기'), icon: 'ext', run: () => navigate(address)}, ...elsewhere]]
    if (!chat) return [tab, state]
    return [tab, state, [
      {name: say('이름 바꾸기'), icon: 'pencil', side: sheet ? undefined : keyOf('rename'), run: () => setRenaming({id, place: tab.length ? 'title' : menu!.place})},
      {name: chat.pinned ? say('고정 풀기') : say('고정'), icon: chat.pinned ? 'unpin' : 'pin', run: async () => {
        await put([id], {pinned: !chat.pinned})
        const order = chat.place === undefined ? undefined : items.filter(i => i.chat?.pinned && i.chat.place !== undefined).sort((a, b) => a.chat!.place! - b.chat!.place!).map(i => i.id)
        if (chat.pinned) toast(say('고정을 풀었습니다'), () => put([id], {pinned: true, order}))
      }},
      at.until ? {name: say('지금 다시 보기'), icon: 'alarm', run: () => bring(id)} : {name: say('나중에 다시 보기'), icon: 'alarm', page: 'snooze'},
      {name: say('꼬리표'), icon: 'tag', side: chat.label?.name, page: 'label'},
      {name: say('내보내기'), icon: 'export', page: 'export'},
      {name: say('걸린 시간'), icon: 'record', run: () => navigate(panelPath(id, 'time'))},
      {name: say('고르기'), icon: 'todo', run: () => picks.pick(id)},
      ...elsewhere,
      ...!desktop && !sheet ? [{name: say('브라우저 새 탭으로 열기'), icon: 'ext', run: () => openOutside(address)} satisfies Choice] : [],
    ], isIdle(item!) ? [{name: say('대화 보관'), icon: 'archive', run: () => archive(id)}] : []]
  }
  return {value, unsettle, settleAll, archiveAll,
    over: <Guard name={say('메뉴')} of={menu && menu.place + menu.id} close={() => { setMenu(undefined); setErasing(undefined); setTiming('') }}>
      {menu && stands && <RowMenu key={menu.place + menu.id} id={menu.id} rows={many ?? [item!]} place={menu.place} at={menu.at} first={menu.page}
        choices={sheet => many ? [choicesOfPicked(many)] : choices(item!, tab!, sheet)} put={(ids, to) => { if (many) picks.end(); return put(ids, to) }} snooze={snooze} pick={setTiming} close={() => setMenu(undefined)}/>}
      {timing && <PickTime title={say('나중에 다시 보기')} pick={at => void snooze(timing, at).catch(toastFailure)} close={() => setTiming('')}/>}
      {erasing && <Erase items={erasing.rows} erase={() => eraseAll(erasing)} close={() => setErasing(undefined)}/>}</Guard>}
}
const forget = (id: string) => tellApp('seen-error ' + id.slice(4))
