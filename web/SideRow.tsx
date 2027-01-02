import { Fragment, useContext, useRef, type FocusEvent, type PointerEvent, type ReactNode } from 'react'
import { conversationPath, exceptionText, startPath, taskPath, type Task } from './api'
import { Dot, type Attention, type Item, Mark } from './attention'
import { Answered } from './Answered'
import { answersOf, conversationCount } from './compared'
import type { LiveConversation } from './conversation'
import { inApp } from './Desktop'
import type { Unsent } from './draft'
import { Icon, IconButton } from './icons'
import { Tick } from './PickBar'
import { usePreferences } from './preferences'
import { lookOf, stateOf, useMark } from './pulls'
import { Rename, RowButton, Rows, useRow } from './rows'
import { LabelMark } from './RowMenu'
import { oneLine } from './Secret'
import { Lines, Summary } from './Summary'
import { say } from './text'
import { hideTip, showTip } from './Tips'

export function TaskRow({task: t, at, current, sub, open}: {task: Task; at: Attention; current: boolean; sub?: boolean; open: () => void}) {
  const exceptions = !t.archived && exceptionText(t.exceptions)
  return <div className="conv" data-place={taskPath(t.id, t.origin_conversation)} {...useRow(t.id, 'side', false)}>
    <button className={'srow' + (sub ? ' sub' : '') + (current ? ' cur' : '')} data-side={t.id} title={[t.id + ' ' + t.title, exceptions].filter(Boolean).join(' · ')} aria-current={current ? 'page' : undefined} onClick={open}>
      <span className="task-id">{t.id}</span><span className={current ? 't' : 't priv'}>{t.title}</span>
      {exceptions && <span className="r">{say('예외')}</span>}
      {t.archived ? <span className="r">{say('보관됨')}</span> : <Dot at={at}/>}
    </button>
    <span className="rowacts"><RowButton id={t.id} place="side"/></span>
  </div>
}

/** One line for all that got the same words, with the state of the most urgent of them. */
export function ComparedRow({item: {id, title, at, members}, path, current, mark, navigate, children}: {item: Item; path: string; current: boolean; mark: string; navigate: (path: string) => void; children: ReactNode}) {
  const {rows} = usePreferences(), line = (at.ask || rows.includes('line')) && at.line
  return <div className={'conv' + mark} data-row={id} data-place={path} draggable={!inApp() && matchMedia('(hover: hover)').matches} {...useRow(id, 'side', false)}>
    <button className={'srow' + (current ? ' cur' : '') + (line ? ' two' : '')} data-side={id} aria-current={current ? 'page' : undefined} onClick={() => navigate(path)}>
      <span className={current ? 't' : 't priv'}>{title}</span><span className="r">{conversationCount(members!.length)}</span><Mark at={at}/>
      {line && <span className={'l2' + (at.kind === 'permission' ? ' mono' : '')}>{line}</span>}
    </button>{children}
    <span className="rowacts"><RowButton id={id} place="side"/></span>
  </div>
}

/** One of those, under its line. Its model tells it from the others. */
export function ModelRow({item, current, navigate}: {item: Item; current: boolean; navigate: (path: string) => void}) {
  const {id, at, chat} = item, summary = useSummary(item), path = conversationPath(id)
  return <div className="conv" data-place={path} data-files={id} {...useRow(id, 'side', false)}>
    <button className={'srow sub' + (current ? ' cur' : '')} data-side={id} aria-current={current ? 'page' : undefined} onClick={() => navigate(path)} {...summary}>
      <span className="t"><Answered by={answersOf(chat!)}/></span><Pull of={chat!}/><Mark at={at}/>
    </button>
    <span className="rowacts"><RowButton id={id} place="side"/></span>
  </div>
}

/** A new conversation that was not sent yet. */
export function UnsentRow({words: {id, text, attached, task}, project, current, remove, navigate}: {words: Unsent; project: string; current: boolean; remove: () => void; navigate: (path: string) => void}) {
  const place = task ? taskPath(task) : startPath(id)
  return <div className="conv" data-place={place}>
    <button className={'srow' + (current ? ' cur' : '')} aria-current={current ? 'page' : undefined} onClick={() => navigate(place)}>
      <Icon name="pencil" className="pen"/><span className={current ? 't' : 't priv'}>{oneLine(text) || say('붙인 것 {n}개', {n: attached})}</span><span className="r priv">{project}</span></button>
    <span className="rowacts"><IconButton name="trash" label={say('지우기')} onClick={remove}/></span>
  </div>
}

/** The pull request of a branch that nothing else works on, one or two words of which the pointer tells. */
function Pull({of: {id, worktree, branch}}: {of: LiveConversation}) {
  const pull = useMark(id, worktree && branch || '')
  return pull && <span className="pull-mark" title={'PR #' + pull.number + ' · ' + stateOf(pull)}><i className={'dot s6 ' + lookOf(pull).dot}/>#{pull.number}</span>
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
  item: Item; chat: LiveConversation; project: string; current: boolean
  /** Where a row dragged over it would go, or that it takes the files. */
  mark: string
  navigate: (path: string) => void; children: ReactNode
}) {
  const {id, title, at} = item
  const {renaming, picks} = useContext(Rows), {group, rows} = usePreferences()
  const row = useRow(id, 'side', true), summary = useSummary(item), named = renaming?.id === id && renaming.place === 'side'
  const line = (at.ask || rows.includes('line')) && at.line
  const facts = [rows.includes('proj') && project && <span className="priv">{project}</span>, rows.includes('branch') && c.branch && <span className="branch"><Icon name="branch"/>{c.branch}</span>,
    rows.includes('stat') && !!c.changed?.files && <Lines changed={c.changed}/>].filter(Boolean)
  const picked = picks.rows.some(i => i.id === id)
  return <div className={'conv' + mark + (picked ? ' picked' : '')} data-row={id} data-place={conversationPath(id)} data-files={id} draggable={!named && !inApp() && matchMedia('(hover: hover)').matches} {...row}>
    {named ? <Rename id={id} title={title} place="side"/>
      : <button className={'srow' + (current ? ' cur' : '') + (line || facts.length ? ' two' : '')} data-side={id} aria-current={current ? 'page' : undefined} aria-keyshortcuts="F2" aria-pressed={picks.picking ? picked : undefined}
        onClick={e => { if (!picks.press(id, 'side', e)) navigate(conversationPath(id)) }} {...summary}>
        {picks.picking && <Tick id={id}/>}
        {c.label && (group !== 'label' || c.pinned) && <LabelMark id={c.label.id}/>}
        <span className={current ? 't' : 't priv'}>{title}</span>
        <Pull of={c}/>
        {c.draft && !current && <span className="r" title={say('보내지 않은 글이 있습니다')}><Icon name="pencil" className="pen"/></span>}
        <Mark at={at}/>
        {line && <span className={'l2' + (at.kind === 'permission' ? ' mono' : '')}>{line}</span>}
        {facts.length > 0 && <span className="l2">{facts.map((fact, i) => <Fragment key={i}>{i > 0 && <span className="sep">·</span>}{fact}</Fragment>)}</span>}
      </button>}
    {!picks.picking && children}
    {!named && !picks.picking && <span className="rowacts"><RowButton id={id} place="side"/></span>}
  </div>
}
