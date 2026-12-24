import { useEffect, useRef, useState, type FormEvent } from 'react'
import { conversationPath, request } from './api'
import { untilText, type Item } from './attention'
import type { Label } from './conversation'
import { timeOf } from './detail'
import { copyChat, saveChat } from './exportChat'
import { Icon, IconButton, type Shape } from './icons'
import { copyLink } from './address'
import { useFloating, useMenu, type Point } from './menu'
import { MenuLine } from './PointMenu'
import { Summary } from './Summary'
import { say } from './text'
import { toast, toastFailure } from './Toast'
import { useRead } from './useRead'

/** Where a row or a name stands: in the list beside the screens, in the overview, over the open conversation, or in a tab. The bar is where picked rows are told. */
export type Place = 'side' | 'now' | 'title' | 'tab' | 'bar'
export const rowOf = (id: string, place: Place) => document.querySelector<HTMLElement>(`[data-${place}="${id}"]`)

/** Where conversations go in the list. What is left out stays; label 0 takes the label off. */
export interface Placing { pinned?: boolean; label?: number; /** All that is in the part of the list they are put in, also what the list does not show. */ order?: string[] }

export type Page = 'snooze' | 'label' | 'export'
const pages: Record<Page, string> = {snooze: say('나중에 다시 보기'), label: say('꼬리표'), export: say('내보내기')}

/** A line of the menu. One with a page opens more lines in its place. */
export type Choice = {name: string; icon?: Shape; side?: string} & ({run: () => unknown; page?: undefined} | {page: Page})

export const LabelMark = ({id}: {id: number}) => <i className="lab" style={{background: `var(--l${(id - 1) % 5 + 1})`}}/>

interface Props {
  /** What it opened on, which has the focus again when it closes. */
  id: string; place: Place; at: Point; first?: Page
  /** The rows its choices are for: one, or all that are picked. */
  rows: Item[]; choices: (sheet: boolean) => Choice[][]
  put: (ids: string[], to: Placing) => Promise<unknown>; snooze: (id: string, until: string) => Promise<unknown>
  close: () => void
}

export function RowMenu({id, rows, place, at, first, choices, put, snooze, close}: Props) {
  const item = rows.length === 1 ? rows[0] : undefined, title = item?.title ?? say('{n}개 골랐습니다', {n: rows.length})
  const [sheet] = useState(() => matchMedia('(hover: none), (max-width: 759.98px)').matches)
  const [page, setPage] = useState(first)
  const {show, setShow, box, onKeyDown} = useMenu(true)
  const done = useRef(close)
  done.current = close
  useEffect(() => { if (!show) done.current() }, [show])
  const start = () => ['[aria-checked=true]', '[role^=menuitem]:not(.back)', 'input'].map(at => box.current?.querySelector<HTMLElement>(at)).find(at => at)?.focus()
  useEffect(start, [page])
  useFloating(show, box, at, () => sheet ? null : rowOf(id, place)?.closest('.task-scroll, .ntable'), () => setShow(false))
  const back = () => rowOf(id, place)?.focus({preventScroll: true})
  // It begins at once: a browser lets a page write to the clipboard only while the press lasts.
  async function choose(run: () => unknown) {
    close()
    back()
    try { await run() } catch (e) { toastFailure(e) }
  }
  const line = (c: Choice) => <MenuLine key={c.name} name={c.name} icon={c.icon} side={c.side ?? (c.page && <Icon name="chev"/>)} press={() => c.page ? setPage(c.page) : choose(c.run)}/>
  const groups = page ? [] : choices(sheet).filter(group => group.length)
  return <div ref={box} onKeyDown={e => { onKeyDown(e); if (e.key === 'Escape') back() }}>
    <div className={'menu on card rowmenu' + (sheet ? ' sheetpop' : '')} role="menu" aria-label={title}>
      {sheet && !page && (item?.chat ? <Summary item={item}/> : <div className="about">{item?.task && <span className="task-id">{item.id} </span>}<span className={item && 'priv'}>{title}</span></div>)}
      {groups.flatMap((group, i) => [i > 0 && <hr key={i}/>, ...group.map(line)])}
      {page && <button type="button" role="menuitem" className="back" onClick={() => setPage(undefined)}><Icon name="back"/><span className="tt">{pages[page]}</span></button>}
      {page === 'snooze' && times().map(([name, icon, until]) => line({name, icon, side: until === 'answer' ? undefined : timeOf(until), run: () => snooze(id, until)}))}
      {page === 'export' && line({name: say('마크다운으로 저장'), icon: 'export', run: () => saveChat(id, title)})}
      {page === 'export' && line({name: say('마크다운으로 복사'), icon: 'copy', run: () => copyChat(id, title)})}
      {page === 'export' && line({name: say('주소 복사'), icon: 'link', run: () => copyLink(conversationPath(id))})}
      {page === 'label' && <Labels now={item?.chat?.label?.id} labeled={rows.some(i => i.chat?.label)} ready={start} choose={choose} set={label => put(rows.filter(i => i.chat).map(i => i.id), {label})}/>}
    </div>
  </div>
}

function times(): [string, Shape, string][] {
  const morning = new Date()
  morning.setDate(morning.getDate() + 1)
  morning.setHours(9, 0, 0, 0)
  return [[say('1시간 뒤'), 'record', new Date(Date.now() + 36e5).toISOString()], [say('내일 아침'), 'record', morning.toISOString()], [say('다음 답이 올 때까지'), 'comment', 'answer']]
}
export const snoozed = (until: string) => until === 'answer' ? say('다음 답이 올 때까지 미뤘습니다') : say('{when}까지 미뤘습니다', {when: untilText(until)})

/** Puts a label on, takes it off, makes one and deletes one. The focus can come in when they are read. */
export function Labels({now, labeled, ready, choose, set}: {now?: number; labeled: boolean; ready: () => void; choose: (run: () => unknown) => void; set: (label: number) => Promise<unknown>}) {
  const read = useRead<Label[]>('/api/labels', 0)
  useEffect(() => { if (read) ready() }, [!!read])
  async function drop({id, name}: Label) {
    const {ids} = await request<{ids: string[]}>('/api/labels/' + id, undefined, undefined, 'DELETE')
    toast(say('꼬리표 ‘{name}’ 지움', {name}), () => request('/api/labels', {id, name, ids}, undefined, 'PUT'))
  }
  function make(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    const name = new FormData(e.currentTarget).get('name') as string
    if (name.trim()) choose(async () => set((await request<Label>('/api/labels', {name})).id))
  }
  return <>
    {read?.error && <p className="banner err" role="alert">{read.error}</p>}
    {read?.data?.map(l => <div className="lrow" key={l.id}>
      <button type="button" role="menuitemradio" aria-checked={l.id === now} onClick={() => choose(() => set(l.id))}><LabelMark id={l.id}/><span className="tt">{l.name}</span></button>
      <IconButton name="trash" label={say('꼬리표 지우기')} onClick={() => choose(() => drop(l))}/>
    </div>)}
    {labeled && <button type="button" role="menuitem" onClick={() => choose(() => set(0))}><Icon name="close"/><span className="tt">{say('꼬리표 떼기')}</span></button>}
    <form className="lnew" onSubmit={make}><input name="name" placeholder={say('새 꼬리표')} aria-label={say('새 꼬리표')} autoComplete="off"/></form>
  </>
}
