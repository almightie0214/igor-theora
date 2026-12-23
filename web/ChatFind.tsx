import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from 'react'
import { conversationEndpoint } from './api'
import { Icon, IconButton } from './icons'
import { say } from './text'
import { useRead } from './useRead'
import { useSettled } from './useSettled'

/** Finding in one conversation: the words, and the message to begin at instead of the latest. */
export interface Finding { chat: string; query: string; event?: number; /** Grows each time it is asked for. */ n: number }

/** A match: the message it is in, which of that message's it is, and its place on the page. */
interface Place { root: Element; nth: number; range: Range }

const lower = (text: string) => { const low = text.toLowerCase(); return low.length === text.length ? low : text }

/** Finds the words in the messages on the page, also where one runs through coloured or bold parts. */
function placesOf(chat: Element, query: string) {
  const places: Place[] = [], wanted = lower(query.trim().replace(/\s/g, ' '))
  if (!wanted) return places
  for (const root of chat.querySelectorAll('.msg .markdown')) {
    const nodes: {node: Text; from: number}[] = []
    let text = ''
    const walk = document.createTreeWalker(root, NodeFilter.SHOW_ELEMENT | NodeFilter.SHOW_TEXT, node =>
      node instanceof Element ? node.matches('button,svg,.cbh,.visually-hidden') ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_SKIP : NodeFilter.FILTER_ACCEPT)
    while (walk.nextNode()) {
      const node = walk.currentNode as Text
      nodes.push({node, from: text.length})
      text += node.data
    }
    const words = lower(text.replace(/\s/g, ' '))
    let part = 0
    const place = (at: number, end: boolean) => {
      while (nodes[part + 1] && (end ? nodes[part + 1].from < at : nodes[part + 1].from <= at)) part++
      return [nodes[part].node, at - nodes[part].from] as const
    }
    for (let at = words.indexOf(wanted), nth = 0; at >= 0; at = words.indexOf(wanted, at + wanted.length), nth++) {
      const range = new Range()
      range.setStart(...place(at, false))
      range.setEnd(...place(at + wanted.length, true))
      places.push({root, nth, range})
    }
  }
  return places
}

/** The matches are painted over the page, which itself does not change. */
function paint(places: Place[], at: number) {
  const marks = globalThis.CSS?.highlights
  marks?.delete('found')
  marks?.delete('here')
  if (!marks || !places.length) return
  marks.set('found', new Highlight(...places.map(p => p.range)))
  if (places[at]) marks.set('here', new Highlight(places[at].range))
}

/** Finds words in the open conversation, from the latest back, also in the part that is not loaded yet. */
export function ChatFind({chat, finding, first, more, load, reveal, close}: {
  chat: RefObject<HTMLDivElement | null>; finding: Finding
  /** The first event on the page, whether there are earlier ones, and what brings them. */
  first: number; more: boolean; load: () => void
  reveal: (range: Range) => void; close: () => void
}) {
  const [query, setQuery] = useState(finding.query)
  const places = useRef<Place[]>([]), here = useRef<Place>(undefined)
  const [found, setFound] = useState({at: -1, count: 0})
  // Where to go once that part of the conversation is there: the latest match, the one before this, the first, or one in a message.
  const [seek, setSeek] = useState<'last' | 'before' | 'first' | number | undefined>(finding.event ?? 'last')
  const settled = useSettled(query.trim())
  const read = useRead<{count: number}>(more && settled ? conversationEndpoint(finding.chat) + '/matches?' + new URLSearchParams({q: settled, before: String(first)}) : '', 0)
  const earlier = more && query.trim() ? settled === query.trim() ? read?.data?.count : undefined : 0
  function look() {
    places.current = placesOf(chat.current!, query)
    const at = places.current.findIndex(p => p.root === here.current?.root && p.nth === here.current.nth)
    paint(places.current, at)
    setFound({at, count: places.current.length})
    return at
  }
  function go(at: number) {
    here.current = places.current[at]
    // A long message shows only its start until it is opened.
    const cut = here.current.root.closest('.words.cut')
    cut?.parentElement?.querySelector<HTMLElement>(':scope > .more')?.click()
    look()
    reveal(here.current.range)
  }
  useLayoutEffect(() => {
    const at = look()
    if (seek === undefined) return
    const list = places.current, event = typeof seek === 'number' ? chat.current!.querySelector('[data-at="item-' + seek + '"]') : null
    const to = seek === 'last' ? list.length - 1 : seek === 'before' ? at - 1 : seek === 'first' ? earlier === 0 ? 0 : -1 : list.findIndex(p => event?.contains(p.root))
    if (list[to]) { setSeek(undefined); go(to) }
    else if (event) {
      // The words are in what it was written with, not in what it shows.
      const range = new Range()
      range.selectNode(event)
      reveal(range)
      setSeek(undefined)
    } else if (typeof seek === 'number' ? more : earlier) load()
    else if (typeof seek === 'number') setSeek('last')
    else if (earlier === 0) setSeek(undefined)
  }, [query, first, seek, earlier])
  // Answers go on, and parts of the page are drawn late.
  useEffect(() => {
    let timer: ReturnType<typeof setTimeout>
    const watch = new MutationObserver(() => { clearTimeout(timer); timer = setTimeout(look, 150) })
    watch.observe(chat.current!, {childList: true, characterData: true, subtree: true})
    return () => { clearTimeout(timer); watch.disconnect() }
  }, [query])
  useEffect(() => () => paint([], -1), [])
  const box = useRef<HTMLInputElement>(null)
  useLayoutEffect(() => { box.current!.focus(); box.current!.select() }, [])
  function step(by: number) {
    const to = found.at + by, last = places.current.length - 1
    if (places.current[to]) go(to)
    else if (earlier) setSeek(by > 0 ? 'first' : 'before')
    else if (last >= 0) go(by > 0 ? 0 : last)
  }
  return <div className="tfind cfind" role="search"><Icon name="search"/>
    <input ref={box} aria-label={say('대화에서 찾기')} placeholder={say('대화에서 찾기')} value={query} spellCheck={false}
      onChange={e => { here.current = undefined; setQuery(e.target.value); setSeek('last') }}
      onKeyDown={e => {
        if (e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229) return
        if (e.key === 'Enter') step(e.shiftKey ? -1 : 1)
        else if (e.key === 'Escape') close()
        else return
        e.preventDefault()
      }}/>
    <span role="status">{!!query.trim() && earlier !== undefined && (found.at < 0 ? 0 : earlier + found.at + 1) + '/' + (earlier + found.count)}</span>
    <IconButton name="up" label={say('이전')} onClick={() => step(-1)}/>
    <IconButton name="down" label={say('다음')} onClick={() => step(1)}/>
    <IconButton name="close" label={say('닫기')} onClick={close}/></div>
}
