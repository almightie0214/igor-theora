import { useRef, useState, type ReactNode } from 'react'
import { tip } from './actions'
import { CommentBubble } from './Code'
import { Icon } from './icons'
import { say } from './text'
import { useBeside, type Bounds } from './useBeside'

/** What can be done with selected words: put them in the next message, alone or with a comment. More can stand after these. */
export function SelectBar({at, finger, add, close, write, children}: {
  /** Where the words are. */ at: Bounds; /** A finger selected them, so the phone has its own menu beside them. */ finger?: boolean
  add: (text: string) => void; close: () => void; write?: (on: boolean) => void; children?: ReactNode
}) {
  const [writing, setWriting] = useState(false), bar = useRef<HTMLDivElement>(null)
  useBeside(bar, at, finger ? 'foot' : 'over')
  // The phone's menu is gone by then. When the keyboard pushes the page up to show the box, words right over it stay in sight.
  if (writing) return <CommentBubble className="over-words" at={at} stand={finger ? 'under' : 'over'} label={say('고른 글에 댓글')} save={add} close={close}/>
  // Pressing a button must not take the selection away first.
  return <div ref={bar} className="selbar card" role="toolbar" aria-label={say('고른 글')} onPointerDown={e => e.preventDefault()} onMouseDown={e => e.preventDefault()}>
    <button type="button" className="btn" title={tip(say('인용'), 'quote')} onClick={() => add('')}><Icon name="quote"/>{say('인용')}</button>
    <button type="button" className="btn" onClick={() => { write?.(true); setWriting(true) }}><Icon name="comment"/>{say('댓글')}</button>{children}</div>
}
