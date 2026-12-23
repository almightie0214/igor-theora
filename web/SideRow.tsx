import { Fragment, useContext, useRef, type FocusEvent, type PointerEvent, type ReactNode } from 'react'
import { conversationPath, type Task } from './api'
import { Dot, untilText, type Attention, type Item } from './attention'
import type { Conversation } from './conversation'
import { Icon } from './icons'
import { Tick } from './PickBar'
import { usePreferences } from './preferences'
import { Rename, RowButton, Rows, useRow } from './rows'
import { LabelMark } from './RowMenu'
import { Lines, Summary } from './Summary'
import { say } from './text'
import { hideTip, showTip } from './Tips'

export function TaskRow({task: t, at, current, sub, open}: {task: Task; at: Attention; current: boolean; sub?: boolean; open: () => void}) {
  return <div className="conv" {...useRow(t.id, 'side', false)}>
    <button className={'srow' + (sub ? ' sub' : '') + (current ? ' cur' : '')} data-side={t.id} title={t.id + ' ' + t.title} aria-current={current ? 'page' : undefined} onClick={open}>
      <span className="task-id">{t.id}</span><span className="t">{t.title}</span>
      {t.archived ? <span className="r">{say('보관됨')}</span> : <Dot at={at}/>}
    </button>
    <span className="rowacts"><RowButton id={t.id} place="side"/></span>
  </div>
}

/** What it is about, beside a row the pointer rests on or the keys stopped at. */
function useSummary(item: Item) {
  const {menu, renaming} = useContext(Rows)
  const over = useRef(false)
  function come(row: Element, wait: number) {
    if (over.current || menu || renaming) return
    over.current = true
    const {x, y, width, height} = row.getBoundingClientRect()
    showTip({at: new DOMRect(x, y - 6, width - 2, height), words: <Summary item={item}/>, look: 'peek sum', beside: true}, wait)
  }
  function go() {
    if (!over.current) return
    over.current = false
    hideTip()
  }
  return {
    onPointerOver(e: PointerEvent) {
      if (e.pointerType !== 'mouse') return
      // What has a title of its own shows that instead.
      if ((e.target as Element).closest('[title]')) return go()
      e.stopPropagation()
      come(e.currentTarget, 400)
    },
    onPointerLeave: go,
    onFocus(e: FocusEvent) { if (e.currentTarget.matches(':focus-visible') && !matchMedia('(hover: none)').matches) come(e.currentTarget, 500) },
    onBlur: go,
  }
}

/** A conversation is one line. What it asks the person stands under its title, and then what the person chose to see of each. */
export function ConversationRow({item, chat: c, project, current, mark, navigate, children}: {
  item: Item; chat: Conversation; project: string; current: boolean
  /** Where a row dragged over it would go. */
  mark: string
  navigate: (path: string) => void; children: ReactNode
}) {
  const {id, title, at} = item
  const {renaming, archiving, picks} = useContext(Rows), {group, rows} = usePreferences()
  const row = useRow(id, 'side', true), summary = useSummary(item), named = renaming?.id === id && renaming.place === 'side'
  const line = (at.ask || rows.includes('line')) && at.line
  const facts = [rows.includes('proj') && project, rows.includes('branch') && c.branch && <span className="branch"><Icon name="branch"/>{c.branch}</span>,
    rows.includes('stat') && !!c.changed?.files && <Lines changed={c.changed}/>].filter(Boolean)
  const picked = picks.rows.some(i => i.id === id)
  return <div className={'conv' + mark + (picked ? ' picked' : '')} data-row={id} draggable={!named && matchMedia('(hover: hover)').matches} {...row}>
    {named ? <Rename id={id} title={title} place="side"/>
      : <button className={'srow' + (current ? ' cur' : '') + (line || facts.length ? ' two' : '')} data-side={id} aria-current={current ? 'page' : undefined} aria-keyshortcuts="F2" aria-pressed={picks.picking ? picked : undefined}
        onClick={e => { if (!picks.press(id, 'side', e)) navigate(conversationPath(id)) }} {...summary}>
        {picks.picking && <Tick id={id}/>}
        {c.label && (group !== 'label' || c.pinned) && <LabelMark id={c.label.id}/>}
        <span className="t">{title}</span>
        {c.draft && !current && <span className="r" title={say('보내지 않은 글이 있습니다')}><Icon name="pencil" className="pen"/></span>}
        {archiving.includes(id) ? <span className="r">{say('보관 중')}</span> : at.until ? <span className="r">{untilText(at.until)}</span> : <Dot at={at}/>}
        {line && <span className={'l2' + (at.kind === 'permission' ? ' mono' : '')}>{line}</span>}
        {facts.length > 0 && <span className="l2">{facts.map((fact, i) => <Fragment key={i}>{i > 0 && <span className="sep">·</span>}{fact}</Fragment>)}</span>}
      </button>}
    {!picks.picking && children}
    {!named && !picks.picking && <span className="rowacts"><RowButton id={id} place="side"/></span>}
  </div>
}
