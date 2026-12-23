import { useState, type ReactNode } from 'react'
import { tip } from './actions'
import { CommentBubble } from './Code'
import { Icon } from './icons'
import { say } from './text'

/** What can be done with selected words: put them in the next message, alone or with a comment. More can stand after these. */
export function SelectBar({place, add, close, write, children}: {
  place: {left: number; top: number}; add: (text: string) => void; close: () => void; write?: (on: boolean) => void; children?: ReactNode
}) {
  const [writing, setWriting] = useState(false)
  if (writing) return <CommentBubble className="over-words" style={place} label={say('고른 글에 댓글')} save={add} close={close}/>
  // Pressing a button must not take the selection away first.
  return <div className="selbar card" style={place} role="toolbar" aria-label={say('고른 글')} onPointerDown={e => e.preventDefault()} onMouseDown={e => e.preventDefault()}>
    <button type="button" className="btn" title={tip(say('인용'), 'quote')} onClick={() => add('')}><Icon name="quote"/>{say('인용')}</button>
    <button type="button" className="btn" onClick={() => { write?.(true); setWriting(true) }}><Icon name="comment"/>{say('댓글')}</button>{children}</div>
}
