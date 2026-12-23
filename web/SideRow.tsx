import { useState, type ReactNode } from 'react'
import { conversationEndpoint, conversationPath, errorText, request, type Task } from './api'
import { Dot, type Attention, type Item } from './attention'
import type { Conversation } from './conversation'
import { Icon, IconButton } from './icons'
import { useContextMenu } from './menu'
import { ErrorBand } from './Panel'
import { say } from './text'
import { toast } from './Toast'

export function TaskRow({task: t, at, current, sub, open}: {task: Task; at: Attention; current: boolean; sub?: boolean; open: () => void}) {
  return <button className={'srow' + (sub ? ' sub' : '') + (current ? ' cur' : '')} title={t.id + ' ' + t.title} aria-current={current ? 'page' : undefined} onClick={open}>
    <span className="task-id">{t.id}</span><span className="t">{t.title}</span>
    {t.archived ? <span className="r">{say('보관됨')}</span> : <Dot at={at}/>}
  </button>
}

/** A conversation is one line. What it asks the person stands under its title. */
export function ConversationRow({item: {title, at}, chat: c, current, navigate, archive, children}: {
  item: Item; chat: Conversation; current: boolean; navigate: (path: string) => void; archive: (id: string) => Promise<void>; children: ReactNode
}) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const pin = c.pinned ? say('고정 해제') : say('상단 고정')
  const {show, box, trigger, onKeyDown, choose} = useContextMenu<HTMLDivElement>(() => navigate(conversationPath(c.id)), !busy)
  async function archiveChat() {
    setBusy(true)
    setError('')
    try { await archive(c.id) }
    catch (e) { setError(errorText(e)) }
    finally { setBusy(false) }
  }
  // The server's list event moves the row, here and on the other screens.
  const pinTo = (pinned: boolean) => request(conversationEndpoint(c.id) + '/pin', {pinned}, undefined, 'PUT')
  const togglePin = () => {
    setError('')
    pinTo(!c.pinned).then(() => {if (c.pinned) toast(say('고정을 풀었습니다'), () => pinTo(true))}, e => setError(errorText(e)))
  }
  return <>
    <div className="conv" ref={box} onKeyDown={onKeyDown}>
      <button className={'srow' + (current ? ' cur' : '') + (at.ask ? ' two' : '')} aria-current={current ? 'page' : undefined} {...trigger}>
        <span className="t">{title}</span>
        {c.draft && !current && <span className="r" title={say('보내지 않은 글이 있습니다')}><Icon name="pencil" className="pen"/></span>}
        {busy ? <span className="r">{say('보관 중')}</span> : <Dot at={at}/>}
        {at.ask && <span className={'l2' + (at.kind === 'permission' ? ' mono' : '')}>{at.line}</span>}
      </button>
      {children}
      <IconButton className="pin" name={c.pinned ? 'unpin' : 'pin'} label={title + ' ' + pin} title={pin} aria-pressed={!!c.pinned} disabled={busy} onClick={togglePin}/>
      {show && <span className="menu on card archive-menu" role="menu" aria-label={title}>
        <button role="menuitem" onClick={() => choose(togglePin)}><Icon name={c.pinned ? 'unpin' : 'pin'}/>{pin}</button>
        {at.state !== 'work' && !at.ask && <button role="menuitem" onClick={() => choose(archiveChat)}><Icon name="archive"/>{say('대화 보관')}</button>}
      </span>}
    </div>
    {error && <ErrorBand stage={say('대화')} text={error}/>}
  </>
}
