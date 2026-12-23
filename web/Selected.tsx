import { useEffect, useRef, useState, type RefObject } from 'react'
import { tip } from './actions'
import { CommentBubble } from './Code'
import { Icon } from './icons'
import { say } from './text'

interface Picked { quote: string; left: number; top: number }

/** What can be done with words selected in the chat or a file: put them in the next message, alone or with a comment. */
export function Selected({chat, add}: {chat: RefObject<HTMLDivElement | null>; add: (quote: string, text?: string) => void}) {
  const [picked, setPicked] = useState<Picked>()
  const [writing, setWriting] = useState(false)
  const held = useRef(false)
  held.current = writing
  useEffect(() => {
    let pressed = false, timer: ReturnType<typeof setTimeout> | undefined
    // The bar comes when the selection rests, by mouse, keys or touch, and moves with the words.
    const look = () => {
      clearTimeout(timer)
      timer = setTimeout(() => {
        if (pressed || held.current || !chat.current) return
        const selection = getSelection(), quote = String(selection ?? '').trim()
        if (!quote || !selection!.rangeCount || !chat.current.contains(selection!.anchorNode)) return setPicked(undefined)
        const words = selection!.getRangeAt(0).getBoundingClientRect(), box = chat.current.getBoundingClientRect()
        if (words.bottom < box.top || words.top > box.bottom) return setPicked(undefined)
        const top = words.top - box.top - 44, touch = matchMedia('(pointer: coarse)').matches
        setPicked({quote, left: words.left + words.width / 2 - box.left, top: Math.min(top > 4 && !touch ? top : words.bottom - box.top + 6, box.height - 48)})
      }, 120)
    }
    const press = () => { pressed = true }
    const release = () => { pressed = false; look() }
    const box = chat.current!
    document.addEventListener('selectionchange', look)
    document.addEventListener('pointerdown', press)
    document.addEventListener('pointerup', release)
    document.addEventListener('pointercancel', release)
    box.addEventListener('scroll', look, {capture: true, passive: true})
    return () => {
      clearTimeout(timer)
      document.removeEventListener('selectionchange', look)
      document.removeEventListener('pointerdown', press)
      document.removeEventListener('pointerup', release)
      document.removeEventListener('pointercancel', release)
      box.removeEventListener('scroll', look, {capture: true})
    }
  }, [chat])
  if (!picked) return null
  const {quote, ...place} = picked
  function done(text?: string) {
    getSelection()?.removeAllRanges()
    setWriting(false)
    setPicked(undefined)
    if (text !== undefined) add(quote, text)
  }
  if (writing) return <CommentBubble className="over-words" style={place} label={say('고른 글에 댓글')} save={done} close={() => done()}/>
  // Pressing a button must not take the selection away first.
  return <div className="selbar card" style={place} role="toolbar" aria-label={say('고른 글')} onPointerDown={e => e.preventDefault()} onMouseDown={e => e.preventDefault()}>
    <button type="button" className="btn" title={tip(say('인용'), 'quote')} onClick={() => done('')}><Icon name="quote"/>{say('인용')}</button>
    <button type="button" className="btn" onClick={() => setWriting(true)}><Icon name="comment"/>{say('댓글')}</button></div>
}
