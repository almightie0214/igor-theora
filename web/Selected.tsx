import { useEffect, useRef, useState, type RefObject } from 'react'
import { Icon } from './icons'
import { SelectBar } from './SelectBar'
import { say } from './text'

interface Picked { quote: string; left: number; top: number }

/** Offers what can be done with words selected in the chat or a file. */
export function Selected({chat, add, ask}: {chat: RefObject<HTMLDivElement | null>; add: (quote: string, text?: string) => void; /** Asks about them on the side. */ ask: (quote: string) => void}) {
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
  return <SelectBar place={place} add={done} close={() => done()} write={setWriting}>
    <button type="button" className="btn" onClick={() => { done(); ask(quote) }}><Icon name="ask"/>{say('곁질문')}</button></SelectBar>
}
