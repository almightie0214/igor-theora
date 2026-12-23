import { useContext, type ReactNode } from 'react'
import { conversationPath, type Task } from './api'
import { Dot, type Attention, type Item } from './attention'
import type { Conversation } from './conversation'
import { Icon } from './icons'
import { Rename, RowButton, Rows, useRow } from './rows'
import { say } from './text'

export function TaskRow({task: t, at, current, sub, open}: {task: Task; at: Attention; current: boolean; sub?: boolean; open: () => void}) {
  return <div className="conv" {...useRow(t.id, 'side', false)}>
    <button className={'srow' + (sub ? ' sub' : '') + (current ? ' cur' : '')} data-side={t.id} title={t.id + ' ' + t.title} aria-current={current ? 'page' : undefined} onClick={open}>
      <span className="task-id">{t.id}</span><span className="t">{t.title}</span>
      {t.archived ? <span className="r">{say('보관됨')}</span> : <Dot at={at}/>}
    </button>
    <span className="rowacts"><RowButton id={t.id} place="side"/></span>
  </div>
}

/** A conversation is one line. What it asks the person stands under its title. */
export function ConversationRow({item: {id, title, at}, chat: c, current, navigate, children}: {
  item: Item; chat: Conversation; current: boolean; navigate: (path: string) => void; children: ReactNode
}) {
  const {renaming, archiving} = useContext(Rows)
  const row = useRow(id, 'side', true), named = renaming?.id === id && renaming.place === 'side'
  return <div className="conv" {...row}>
    {named ? <Rename id={id} title={title} place="side"/>
      : <button className={'srow' + (current ? ' cur' : '') + (at.ask ? ' two' : '')} data-side={id} aria-current={current ? 'page' : undefined} aria-keyshortcuts="F2" onClick={() => navigate(conversationPath(id))}>
        <span className="t">{title}</span>
        {c.draft && !current && <span className="r" title={say('보내지 않은 글이 있습니다')}><Icon name="pencil" className="pen"/></span>}
        {archiving.includes(id) ? <span className="r">{say('보관 중')}</span> : <Dot at={at}/>}
        {at.ask && <span className={'l2' + (at.kind === 'permission' ? ' mono' : '')}>{at.line}</span>}
      </button>}
    {children}
    {!named && <span className="rowacts"><RowButton id={id} place="side"/></span>}
  </div>
}
