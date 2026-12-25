import { useLayoutEffect, useMemo, useRef, useState, type RefObject } from 'react'
import { useActions } from './actions'
import type { WordOutline } from './conversation'
import { timeOf } from './detail'
import { Icon, IconButton } from './icons'
import { say } from './text'
import { hideTip, ownTip } from './Tips'

/** Takes the marks of Markdown out of a piece of text. */
export const unmarked = (text: string) => text.replace(/[*`#>|]/g,'').replace(/\s+/g,' ')
const bare = (text: string) => unmarked(text).trim()

/** Finds the way in a long chat: a rail with a tick for each word of the person and a short one for each thing to do begun after it, the list of them, and a line at the top
 * with the word whose answer is being read once it has scrolled away. */
export function ChatOutline({chat, words, loaded, changed, jump: jumpTo, fold}: {
  chat: RefObject<HTMLDivElement | null>; words: WordOutline[]; loaded: number; changed: Set<number>; jump: (place: string) => void
  /** What shuts the work of a word's answer, when it is open. */
  fold: (seq: number) => (() => void) | undefined
}) {
  const jump = (seq: number) => jumpTo('word-'+seq)
  const [open,setOpen] = useState(false)
  const [active,setActive] = useState<number>()
  const [passed,setPassed] = useState<number>()
  const rail = useRef<HTMLButtonElement>(null)
  const list = useRef<HTMLElement>(null)
  useLayoutEffect(() => {
    const box = chat.current!
    const nodes = box.querySelectorAll<HTMLElement>('[data-at^="word-"]')
    const seqOf = (node: HTMLElement) => Number(node.dataset.at!.slice(5))
    function track() {
      // Find the first visible word without measuring every turn on each scroll.
      const {top,bottom} = box.getBoundingClientRect()
      let lo = 0, hi = nodes.length
      while (lo < hi) {
        const mid = (lo + hi) >> 1
        if (nodes[mid].getBoundingClientRect().bottom <= top) lo = mid + 1
        else hi = mid
      }
      // In a long answer, its word may already have scrolled out of sight.
      const node = lo < nodes.length && nodes[lo].getBoundingClientRect().top < bottom ? nodes[lo] : nodes[lo-1]
      setActive(node ? seqOf(node) : undefined)
      // The word before the first one on the page may not be loaded yet.
      const before = nodes[lo-1] ? seqOf(nodes[lo-1]) : nodes.length ? words[words.findIndex(w => w.seq === seqOf(nodes[0]))-1]?.seq : undefined
      const next = lo < nodes.length && nodes[lo].getBoundingClientRect().top < top+40
      setPassed(bottom > top && !next ? before : undefined)
    }
    const resize = new ResizeObserver(track)
    resize.observe(box)
    resize.observe(box.firstElementChild!)
    box.addEventListener('scroll',track)
    track()
    return () => {resize.disconnect(); box.removeEventListener('scroll',track)}
  }, [chat,loaded,words])
  useLayoutEffect(() => {
    for (const box of [rail.current,list.current]) {
      const current = box?.querySelector<HTMLElement>('[aria-current]')
      if (box && current) box.scrollTop = current.offsetTop + (current.offsetHeight - box.clientHeight)/2
    }
  }, [open,active])
  // The word the keys went to last, until the person scrolls away from it: near the end of a chat
  // several words are in sight at once, and where the chat stands no longer tells which one it was.
  const at = useRef<number>(undefined)
  useLayoutEffect(() => {
    const box = chat.current!
    const forget = () => {at.current = undefined}
    const events = ['wheel','pointerdown','touchmove']
    for (const name of events) box.addEventListener(name,forget,{passive:true})
    return () => {for (const name of events) box.removeEventListener(name,forget)}
  }, [chat])
  function step(by: number) {
    const box = chat.current!, {top,height} = box.getBoundingClientRect()
    const seqs = words.map(w => w.seq)
    let to = at.current === undefined ? -1 : seqs.indexOf(at.current) + by
    if (at.current === undefined) {
      const above = (seq: number) => (box.querySelector('[data-at="word-'+seq+'"]')?.getBoundingClientRect().top ?? -Infinity) < top + height/2
      to = by < 0 ? seqs.findLastIndex(above) : seqs.findIndex(seq => !above(seq))
    }
    if (seqs[to] === undefined) return
    at.current = seqs[to]
    jump(seqs[to])
  }
  useActions({prevWord: () => step(-1), nextWord: () => step(1)})
  const ticks = useMemo(() => {
    // A press goes there.
    const tip = (...about: Parameters<typeof ownTip>) => {const {onPointerOver,onPointerLeave} = ownTip(...about); return {onPointerOver,onPointerLeave}}
    return words.flatMap(({seq,summary,answer,chapters}) => [
      <span key={seq} data-place={'word-'+seq} aria-current={seq === active ? 'location' : undefined} className={changed.has(seq) ? 'changed' : ''} {...tip(<><b>{bare(summary)}</b>{bare(answer)}</>, {look:'peek',beside:true})}/>,
      ...chapters?.map(({event,title}) => <i key={'c'+event} data-place={'item-'+event} {...tip(title, {beside:true})}/>) ?? []])
  }, [words,active,changed])
  function close() {
    rail.current?.focus({preventScroll:true})
    setOpen(false)
  }
  const above = words.find(w => w.seq === passed), shut = above && fold(above.seq)
  return <>{above && <div className="passed-word"><button type="button" onClick={() => jump(above.seq)}><Icon name="up"/><span>{bare(above.summary)}</span></button>
    {shut && <IconButton name="fold" label={say('작업 과정 접기')} onClick={shut}/>}</div>}
  <div className="chat-outline"
    onBlur={e => {if (!e.currentTarget.contains(e.relatedTarget)) setOpen(false)}}
    onKeyDown={e => {if (e.key === 'Escape' && open) {e.preventDefault(); close()}}}>
    <button ref={rail} className="outline-rail" aria-label={say('채팅 이력 바로가기')} aria-expanded={open}
      onFocus={e => {if (e.currentTarget.matches(':focus-visible')) setOpen(true)}}
      onClick={e => {
        const tick = (e.target as Element).closest<HTMLElement>('[data-place]')
        if (!tick) return setOpen(!open)
        hideTip()
        jumpTo(tick.dataset.place!)
      }}>
      {ticks}
    </button>
    {open && <nav ref={list} role="navigation" className="outline-list card" aria-label={say('채팅 이력 바로가기')}>
      {words.map(({seq,summary,recorded_at},i) => <button key={seq} title={summary} aria-current={seq === active ? 'location' : undefined}
        onClick={() => {close(); jump(seq)}}>
        <span>{i+1}</span><span>{summary}</span>{changed.has(seq) && <small>{say('변경')}</small>}<time dateTime={recorded_at}>{timeOf(recorded_at)}</time>
      </button>)}
    </nav>}
  </div></>
}
