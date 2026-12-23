import { useLayoutEffect, useMemo, useRef, useState, type RefObject } from 'react'
import { useActions } from './actions'
import type { WordOutline } from './conversation'
import { timeOf } from './detail'
import { say } from './text'

export function ChatOutline({chat, words, loaded, changed, jump}: {
  chat: RefObject<HTMLDivElement | null>; words: WordOutline[]; loaded: number; changed: Set<number>; jump: (seq: number) => void
}) {
  const [open,setOpen] = useState<'' | 'hover' | 'focus'>('')
  const [active,setActive] = useState<number>()
  const rail = useRef<HTMLButtonElement>(null)
  const list = useRef<HTMLElement>(null)
  useLayoutEffect(() => {
    const box = chat.current!
    const nodes = box.querySelectorAll<HTMLElement>('[id^="word-"]')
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
      setActive(node ? Number(node.id.slice(5)) : undefined)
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
      const above = (seq: number) => (document.getElementById('word-'+seq)?.getBoundingClientRect().top ?? -Infinity) < top + height/2
      to = by < 0 ? seqs.findLastIndex(above) : seqs.findIndex(seq => !above(seq))
    }
    if (seqs[to] === undefined) return
    at.current = seqs[to]
    jump(seqs[to])
  }
  useActions({prevWord: () => step(-1), nextWord: () => step(1)})
  const ticks = useMemo(() => words.map(({seq}) => <span key={seq} aria-current={seq === active ? 'location' : undefined}
    className={changed.has(seq) ? 'changed' : ''}/>), [words,active,changed])
  function close() {
    rail.current?.focus({preventScroll:true})
    setOpen('')
  }
  return <div className="chat-outline" onMouseEnter={() => setOpen(v => v || 'hover')} onMouseLeave={() => setOpen(v => v === 'hover' ? '' : v)}
    onBlur={e => {if (!e.currentTarget.contains(e.relatedTarget)) setOpen('')}}
    onKeyDown={e => {if (e.key === 'Escape' && open) {e.preventDefault(); close()}}}>
    <button ref={rail} className="outline-rail" aria-label={say('채팅 이력 바로가기')} aria-expanded={!!open}
      onFocus={e => {if (e.currentTarget.matches(':focus-visible')) setOpen('focus')}}
      onClick={() => setOpen(v => v === 'focus' ? '' : 'focus')}>
      {ticks}
    </button>
    {open && <nav ref={list} role="navigation" className="outline-list card" aria-label={say('채팅 이력 바로가기')}>
      {words.map(({seq,summary,recorded_at},i) => <button key={seq} title={summary} aria-current={seq === active ? 'location' : undefined}
        onClick={() => {close(); jump(seq)}}>
        <span>{i+1}</span><span>{summary}</span>{changed.has(seq) && <small>{say('변경')}</small>}<time dateTime={recorded_at}>{timeOf(recorded_at)}</time>
      </button>)}
    </nav>}
  </div>
}
