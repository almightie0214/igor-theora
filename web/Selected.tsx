import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from 'react'
import { Icon } from './icons'
import { SelectBar } from './SelectBar'
import { say } from './text'
import { boundsIn, type Bounds } from './useBeside'

/** Words that were picked. finger: by a finger. loose: the browser let go of them, so it no longer shows which they are. out: they are scrolled out of sight. */
interface Picked { quote: string; range: Range; at: Bounds; finger: boolean; loose: boolean; out: boolean }

/** The texts of a range that a selection takes, without what the page keeps out of one: the numbers of lines, or on a phone the names of files. */
function textsIn(range: Range) {
  const {startContainer, startOffset, endContainer, endOffset, commonAncestorContainer} = range, texts: StaticRange[] = []
  const walk = document.createTreeWalker(commonAncestorContainer.parentNode!, NodeFilter.SHOW_TEXT, node =>
    range.intersectsNode(node) && getComputedStyle(node.parentElement!).webkitUserSelect !== 'none' ? NodeFilter.FILTER_ACCEPT : NodeFilter.FILTER_SKIP)
  while (walk.nextNode()) {
    const node = walk.currentNode as Text
    texts.push(new StaticRange({startContainer: node, startOffset: node === startContainer ? startOffset : 0, endContainer: node, endOffset: node === endContainer ? endOffset : node.length}))
  }
  return texts
}
/** Paints words the way a selection does, without being one. The page itself does not change. */
function usePainted(range?: Range) {
  useLayoutEffect(() => {
    const marks = globalThis.CSS?.highlights
    if (!range || !marks) return
    const mark = marks.get('picked') ?? new Highlight(), texts = textsIn(range)
    for (const text of texts) mark.add(text)
    marks.set('picked', mark)
    return () => { for (const text of texts) mark.delete(text) }
  }, [range])
}

/** Offers what can be done with words selected in the chat or a file. The browser lets go of them before the person is done: when the box of a comment takes the focus, and when
 * a finger puts the phone's own menu away. Then they stay picked and are painted here. */
export function Selected({chat, add, ask}: {chat: RefObject<HTMLDivElement | null>; add: (quote: string, text?: string) => void; /** Asks about them on the side. */ ask: (quote: string) => void}) {
  const [picked, setPicked] = useState<Picked>()
  const [writing, setWriting] = useState(false)
  const now = useRef({picked, writing})
  now.current = {picked, writing}
  usePainted(picked && (writing || picked.loose) ? picked.range : undefined)
  useEffect(() => {
    const box = chat.current!
    // keeps: the words outlast the browser's selection. ends: the press that is going on is the one that ends them.
    let pressed = false, finger = false, keeps = false, ends = false, timer: ReturnType<typeof setTimeout> | undefined
    const placeOf = (range: Range) => {
      const at = boundsIn(box, range.getBoundingClientRect())
      return {at, out: at.bottom < 0 || at.top > box.clientHeight}
    }
    // When their part of the page was drawn anew they are nowhere, and a comment on them stays where it is.
    const moved = (picked: Picked) => picked.range.collapsed ? picked : {...picked, ...placeOf(picked.range)}
    function look() {
      const {picked, writing} = now.current
      if (pressed || writing) return
      const selection = getSelection()!, quote = String(selection).trim()
      if (quote && selection.rangeCount && box.contains(selection.anchorNode)) {
        if (quote !== picked?.quote) keeps = finger
        const range = selection.getRangeAt(0).cloneRange()
        setPicked({quote, range, finger, loose: false, ...placeOf(range)})
      } else setPicked(picked && keeps && selection.isCollapsed && !picked.range.collapsed ? {...moved(picked), loose: true} : undefined)
    }
    // The bar comes when the selection rests, by mouse, keys or touch, and moves with the words.
    const soon = () => {
      clearTimeout(timer)
      timer = setTimeout(look, 120)
    }
    // What is kept is painted at once, so that it does not blink.
    const changed = () => { if (keeps && getSelection()!.isCollapsed) look(); else soon() }
    const press = (e: PointerEvent) => {
      const on = e.target as Element, {picked, writing} = now.current
      pressed = true
      if (on.closest('.selbar, .cbubble')) return
      finger = e.pointerType !== 'mouse'
      // The press that put the phone's menu away kept them, and the next one ends them. So does one on anything that does something: the person went on.
      ends = !!picked?.loose && !writing
      if (on.closest('a, button, input, textarea, select, summary, label')) keeps = false
    }
    const release = (e: PointerEvent) => {
      pressed = false
      // One that became a scroll is canceled.
      if (ends && e.type === 'pointerup') setPicked(undefined)
      ends = false
      soon()
    }
    const events = new AbortController(), {signal} = events, sized = new ResizeObserver(() => setPicked(picked => picked && moved(picked)))
    sized.observe(box)
    document.addEventListener('selectionchange', changed, {signal})
    document.addEventListener('pointerdown', press, {signal})
    for (const kind of ['pointerup', 'pointercancel'] as const) document.addEventListener(kind, release, {signal})
    // The phone's menu copied them, or a key did something with them.
    for (const kind of ['copy', 'keydown'] as const) document.addEventListener(kind, () => { keeps = false }, {signal})
    box.addEventListener('scroll', soon, {signal, capture: true, passive: true})
    return () => {
      clearTimeout(timer)
      sized.disconnect()
      events.abort()
    }
  }, [chat])
  // The bar comes back with the words.
  if (!picked || picked.out && !writing) return null
  const {quote, at, finger} = picked
  function done(text?: string) {
    getSelection()?.removeAllRanges()
    setWriting(false)
    setPicked(undefined)
    if (text !== undefined) add(quote, text)
  }
  return <SelectBar at={at} finger={finger} add={done} close={() => done()} write={setWriting}>
    <button type="button" className="btn" onClick={() => { done(); ask(quote) }}><Icon name="ask"/>{say('곁질문')}</button></SelectBar>
}
