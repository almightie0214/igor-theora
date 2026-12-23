import { createContext, useContext, useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type MouseEvent, type ReactNode } from 'react'
import { act, keyOf } from './actions'
import { conversationEndpoint, conversationPath, isRunning, request, taskEndpoint, taskPath } from './api'
import type { Item } from './attention'
import { send as tellApp } from './Desktop'
import { Icon, IconButton, type Shape } from './icons'
import { useFloating, useLongPress, useMenu, type Point } from './menu'
import './rows.css'
import { Summary } from './Summary'
import { say } from './text'
import { toast, toastFailure } from './Toast'

/** Where a row or a name stands: in the list beside the screens, in the overview, or over the open conversation. */
type Place = 'side' | 'now' | 'title'

interface RowsValue {
  open: (id: string, place: Place, at: Point) => void
  /** The row whose menu is open, and the one whose name is being changed. */
  menu?: {id: string; place: Place; at: Point}
  renaming?: {id: string; place: Place}
  rename: (id: string, place: Place) => void
  name: (id: string, title: string) => Promise<unknown>
  named: () => void
  archiving: string[]
}
export const Rows = createContext<RowsValue>({open() {}, rename() {}, name: async () => {}, named() {}, archiving: []})

const rowOf = (id: string, place: Place) => document.querySelector<HTMLElement>(`[data-${place}="${id}"]`)
const isApp = (id: string) => id.startsWith('app-')
/** What was looked at can wait again: the last answer, the error, or how a Task ended. */
export const canWait = ({at, task}: Item) => at.state === 'seen' && !!(task ? task.ended_at : at.line)
export const canSettle = ({at}: Item) => at.state === 'wait' && !at.ask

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

/** Changes the name of a conversation where it stands. Leaving the box keeps the new name, Escape the old one. */
export function Rename({id, title, place}: {id: string; title: string; place: Place}) {
  const {name, named} = useContext(Rows)
  const box = useRef<HTMLInputElement>(null)
  const over = useRef(false)
  useLayoutEffect(() => box.current!.select(), [])
  async function end(save: boolean, back: boolean) {
    if (over.current) return
    over.current = true
    const next = box.current!.value.trim()
    if (save && next && next !== title) await name(id, next).catch(toastFailure)
    named()
    if (back) requestAnimationFrame(() => place === 'title' ? act('box') : rowOf(id, place)?.focus())
  }
  return <input className="rename" ref={box} defaultValue={title} aria-label={say('대화 이름')} autoComplete="off" onClick={e => e.stopPropagation()} onBlur={() => void end(true, false)}
    onKeyDown={e => {
      if (e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229 || e.key !== 'Enter' && e.key !== 'Escape') return
      e.preventDefault()
      void end(e.key === 'Enter', true)
    }}/>
}

interface Around {
  items: Item[]; desktop: boolean
  /** The conversation and the Task on the screen, unless the overview covers them. */
  shown: string[]
  /** Closes the row that is open in the overview when it is one of these. */
  fold: (ids: string[]) => void
  hideErrors: (ids: string[], hide: boolean) => void
  navigate: (path: string) => void; refresh: () => void
  archive: (id: string) => Promise<void>
  /** Leaves the screen that shows one of these. Returns the way back. */
  leave: (ids: string[]) => () => void
}

/** What a person can do to the rows besides opening them, and the menu that offers it. */
export function useRows({items, desktop, shown, fold, hideErrors, navigate, archive, leave, refresh}: Around) {
  const [menu, setMenu] = useState<RowsValue['menu']>()
  const [renaming, setRenaming] = useState<RowsValue['renaming']>()
  const [archiving, setArchiving] = useState<string[]>([])
  // An open row would count as looked at right away.
  const settle = (ids: string[]) => { fold(ids); return request('/api/seen', {ids}) }
  const unsettle = (ids: string[]) => {
    fold(ids)
    if (shown.some(id => ids.includes(id))) navigate('/')
    return request('/api/unseen', {ids})
  }
  const pin = (id: string, pinned: boolean) => request(conversationEndpoint(id) + '/pin', {pinned}, undefined, 'PUT')
  const halt = ({id, at, chat, task, kids}: Item) => Promise.all(chat && at.kind !== 'task' ? [request(conversationEndpoint(id) + '/interrupt', {})]
    : (task ? [task] : kids).filter(isRunning).map(t => request(taskEndpoint(t.id) + '/stop', {})))
  async function putAway(id: string) {
    setArchiving(now => [...now, id])
    try { await archive(id) }
    finally { setArchiving(now => now.filter(other => other !== id)) }
  }
  const value: RowsValue = {
    menu, open: (id, place, at) => setMenu({id, place, at}), renaming, rename: (id, place) => setRenaming({id, place}), named: () => setRenaming(undefined),
    name: (id, title) => request(conversationEndpoint(id) + '/title', {title}, undefined, 'PUT'), archiving,
  }
  /** Settles all that only waits to be looked at. */
  async function settleAll(rows: Item[]) {
    const ids = rows.filter(canSettle).map(i => i.id), errors = ids.filter(isApp), rest = ids.filter(id => !isApp(id))
    if (rest.length) await settle(rest)
    else fold(errors)
    hideErrors(errors, true)
    toast(say('{n}개를 확인함으로 바꿨습니다', {n: ids.length}), async () => {
      hideErrors(errors, false)
      if (rest.length) await unsettle(rest)
    }, () => errors.forEach(forget))
  }
  async function archiveAll(rows: Item[]) {
    const ids = rows.filter(i => i.chat).map(i => i.id)
    fold(ids)
    const {done, error} = await request<{done: string[]; error?: string}>('/api/archives', {ids})
    const back = leave(done)
    refresh()
    if (error) return toastFailure(error)
    toast(say('{n}개를 보관했습니다', {n: done.length}), async () => {
      const {error} = await request<{error?: string}>('/api/archives/restore', {ids: done})
      refresh()
      back()
      if (error) toastFailure(error)
    })
  }
  const item = menu && (items.find(i => i.id === menu.id) ?? items.flatMap(i => i.kids).filter(t => t.id === menu.id).map((t): Item => ({id: t.id, title: t.title, repo: t.repo, task: t, kids: [], at: {state: isRunning(t) ? 'work' : 'seen'}}))[0])
  function choices({id, at, chat, task, title}: Item, sheet: boolean): Choice[][] {
    const alone = items.some(i => i.id === id)
    const state: Choice[] = [
      at.state === 'work' && {name: say('멈추기'), icon: 'stop', run: () => halt(item!)},
      canSettle(item!) && {name: say('확인함으로 바꾸기'), icon: 'check', run: () => isApp(id) ? forget(id) : settle([id])},
      alone && canWait(item!) && {name: say('확인 필요로 바꾸기'), icon: 'unread', run: () => unsettle([id])},
    ].filter(c => !!c) as Choice[]
    if (task) return [[...state, {name: say('Task 보기'), icon: 'ext', run: () => navigate(taskPath(id, task.origin_conversation))}]]
    if (!chat) return [state]
    return [state, [
      {name: say('이름 바꾸기'), icon: 'pencil', key: keyOf('rename'), run: () => setRenaming({id, place: menu!.place})},
      {name: chat.pinned ? say('고정 풀기') : say('고정'), icon: chat.pinned ? 'unpin' : 'pin', run: async () => {
        await pin(id, !chat.pinned)
        if (chat.pinned) toast(say('고정을 풀었습니다'), () => pin(id, true))
      }},
      ...!desktop && !sheet ? [{name: say('새 탭으로 열기'), icon: 'ext', run: () => { window.open(conversationPath(id), '_blank', 'noopener') }} satisfies Choice] : [],
    ], at.state !== 'work' && !at.ask ? [{name: say('대화 보관'), icon: 'archive', run: () => putAway(id)}] : []]
  }
  return {value, unsettle, settleAll, archiveAll,
    rowMenu: menu && item && <RowMenu key={menu.place + menu.id} item={item} place={menu.place} at={menu.at} choices={choices} close={() => setMenu(undefined)}/>}
}
const forget = (id: string) => tellApp('seen-error ' + id.slice(4))

interface Choice { name: string; icon: Shape; key?: string; run: () => unknown }

function RowMenu({item, place, at, choices, close}: {item: Item; place: Place; at: Point; choices: (item: Item, sheet: boolean) => Choice[][]; close: () => void}) {
  const [sheet] = useState(() => matchMedia('(hover: none), (max-width: 759.98px)').matches)
  const {show, setShow, box, onKeyDown} = useMenu(true)
  const done = useRef(close)
  done.current = close
  useEffect(() => { if (!show) done.current() }, [show])
  useFloating(show, box, at, () => sheet ? null : rowOf(item.id, place)?.closest('.task-scroll, .ntable'), () => setShow(false))
  const back = () => rowOf(item.id, place)?.focus({preventScroll: true})
  function choose(run: Choice['run']) {
    close()
    back()
    Promise.resolve().then(run).catch(toastFailure)
  }
  const groups = choices(item, sheet).filter(group => group.length)
  return <div ref={box} onKeyDown={e => { onKeyDown(e); if (e.key === 'Escape') back() }}>
    <div className={'menu on card rowmenu' + (sheet ? ' sheetpop' : '')} role="menu" aria-label={item.title}>
      {sheet && (item.chat ? <Summary item={item}/> : <div className="about">{item.task && <span className="task-id">{item.id} </span>}{item.title}</div>)}
      {groups.map((group, i) => <Group key={i} first={!i}>{group.map(c => <button type="button" role="menuitem" key={c.icon + c.name} onClick={() => choose(c.run)}><Icon name={c.icon}/><span className="tt">{c.name}</span>{c.key && !sheet && <span className="r">{c.key}</span>}</button>)}</Group>)}
    </div>
  </div>
}
const Group = ({first, children}: {first: boolean; children: ReactNode}) => <>{!first && <hr/>}{children}</>
