import { Fragment, memo, useEffect, useEffectEvent, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type KeyboardEvent, type MouseEvent } from 'react'
import { tip } from './actions'
import { painted, useChangeColours, type Piece } from './colours'
import { Icon } from './icons'
import { offerLines } from './selection'
import { say } from './text'

/** A comment sent ahead of the next words: on lines of the file or change view, on a canvas frame (canvas names it;
 * path and line are then empty) or on words selected anywhere (only quote, and no text when they are just quoted).
 * turn is '' in the file view; deleted marks lines the change removed, numbered as they were before the change. */
export interface PanelComment { path: string; line: number; to?: number; turn: string; deleted?: boolean; quote: string; text: string; canvas?: string }
/** The line a comment or a link points at, or the lines up to another: their numbers on one side of a change. */
export interface LineHit { line: number; to?: number; deleted?: boolean }
export const commentKey = (c: {path: string; line: number; turn: string; deleted?: boolean; canvas?: string}) => [c.turn, c.path, c.line, c.deleted ? 'd' : '', c.canvas ?? ''].join('\n')
/** The numbers of one line or more, as an address writes them. */
export const rangeOf = (from: number, to = 0) => from + (to > from ? '-' + to : '')
export type AddComment = (comment: PanelComment) => void

/** One shown line: n is the line number a comment refers to; kind a/d marks added and deleted lines, h a hunk header. */
export interface CodeLine { n: number; kind: '' | 'a' | 'd' | 'h'; text: string }

const signs = {'': ' ', a: '+', d: '−', h: ''}

/** A small box to write a comment in, over what it is about. */
export function CommentBubble({label, where, className = '', style, save, close}: {
  label: string; where?: string; className?: string; style?: CSSProperties; save: (text: string) => void; close: () => void
}) {
  const [text, setText] = useState('')
  const send = () => text.trim() ? save(text.trim()) : close()
  return <div className={'cbubble ' + className} style={style} role="group" aria-label={label}>
    <textarea aria-label={say('댓글')} placeholder={say('댓글')} autoFocus value={text} onChange={e => setText(e.target.value)}
      onKeyDown={e => {
        if (e.key === 'Escape') { e.preventDefault(); close() }
        else if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) { e.preventDefault(); send() }
      }}/>
    <div className="row"><span className="dim">{where}</span>
      <button className="btn" onClick={close}>{say('취소')}</button>
      <button className="btn primary" disabled={!text.trim()} onClick={send}>{say('댓글')}</button></div></div>
}

/** The lines the person chose, on one side of a change. `at` is the one they began with. */
interface Picked { from: number; to: number; at: number; deleted: boolean }
const within = (l: CodeLine, range?: {from: number; to: number; deleted?: boolean}) => !!range && l.n >= range.from && l.n <= range.to && (l.kind === 'd') === !!range.deleted

/** A line. Many of them stand on a page, so one is drawn again only when something about it changes. */
const Row = memo(function Row({line, colours, look, stop}: {line: CodeLine; colours?: Piece[]; look: string; stop: boolean}) {
  return <div className={['l', line.kind, look].filter(Boolean).join(' ')}>
    <button type="button" className="n" data-n={line.n} tabIndex={stop ? 0 : -1} aria-label={say('{n}번째 줄 고르기', {n: line.n})}>{line.n}</button>
    <span className="sg">{signs[line.kind]}</span><span>{painted(line.text, colours)}</span></div>
})

/** Code with line numbers. A press on a number takes the line, a drag or Shift more of them, to comment on or to name in the message. */
export function CodeLines({path, turn, text, lines: given, language, hit, commented, add, mention, label}: {
  path: string; turn: string
  /** The text of a file, or else the lines of a change. */
  text?: string; lines?: CodeLine[]
  language: string; hit?: LineHit; commented: Set<string>; add: AddComment; mention: (words: string) => void; label: string
}) {
  const lines = useMemo(() => given ?? (text ?? '').replace(/\n$/, '').split('\n').map((text, i): CodeLine => ({n: i + 1, kind: '', text})), [given, text])
  const colours = useChangeColours(lines, language)
  const box = useRef<HTMLDivElement>(null)
  const [picked, pick] = useState<Picked>(), [doing, setDoing] = useState<'drag' | 'write' | ''>('')
  useLayoutEffect(() => {
    // Scroll the panel body only: scrollIntoView would also move the page and the phone sheet.
    const row = hit?.line ? box.current?.querySelector<HTMLElement>('.l.hit') : null
    const body = row?.closest<HTMLElement>('.pbody')
    if (row && body) body.scrollTop = row.getBoundingClientRect().top - body.getBoundingClientRect().top + body.scrollTop - body.clientHeight / 2
  }, [hit?.line, hit?.deleted, lines])

  const numberOf = (at: Element | null) => at?.closest('.l')?.querySelector<HTMLElement>('.n')
  /** Takes the line of a number, alone or with those up to the first one. */
  function take(number: HTMLElement, more: boolean) {
    const n = Number(number.dataset.n), deleted = number.parentElement!.classList.contains('d')
    getSelection()?.removeAllRanges()
    pick(now => {
      if (more && now) return now.deleted === deleted ? {...now, from: Math.min(now.at, n), to: Math.max(now.at, n)} : now
      return now && now.from === n && now.to === n && now.deleted === deleted ? undefined : {from: n, to: n, at: n, deleted}
    })
  }
  function press(e: MouseEvent) {
    const number = (e.target as Element).closest<HTMLElement>('.n')
    if (!number || e.button) return
    // The words of the lines are not selected on the way.
    e.preventDefault()
    number.focus({preventScroll: true})
    const touch = matchMedia('(pointer: coarse)').matches
    take(number, e.shiftKey || touch)
    if (touch) return setDoing('')
    setDoing('drag')
    let last: HTMLElement | null | undefined = number
    const move = (e: globalThis.MouseEvent) => {
      if (!e.buttons) return end()
      const over = numberOf(document.elementFromPoint(e.clientX, e.clientY))
      if (over && over !== last && box.current?.contains(over)) take(last = over, true)
    }
    const end = () => {
      removeEventListener('mousemove', move)
      removeEventListener('mouseup', end)
      setDoing('')
    }
    addEventListener('mousemove', move)
    addEventListener('mouseup', end)
  }
  function onKeyDown(e: KeyboardEvent) {
    const number = (e.target as Element).closest<HTMLElement>('.n')
    if (e.key === 'Escape' && picked && !e.defaultPrevented) { e.preventDefault(); return pick(undefined) }
    if (!number || e.ctrlKey || e.metaKey || e.altKey) return
    if (e.key === 'Enter' || e.key === ' ') take(number, e.shiftKey)
    else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      const all = [...box.current!.querySelectorAll<HTMLElement>('.n')], next = all[all.indexOf(number) + (e.key === 'ArrowDown' ? 1 : -1)]
      next?.focus()
      if (next && e.shiftKey) take(next, true)
    } else return
    e.preventDefault()
  }

  const last = picked ? lines.findLastIndex(l => within(l, picked)) : -1, range = picked && rangeOf(picked.from, picked.to)
  const done = () => { pick(undefined); setDoing('') }
  const put = useEffectEvent(() => { mention('@' + path + ':' + range); done() })
  const canPut = !!picked && !picked.deleted
  useEffect(() => canPut ? offerLines(() => put()) : undefined, [canPut])
  const stop = Math.max(0, lines.findIndex(l => l.kind !== 'h' && (picked ? l.n === picked.at && (l.kind === 'd') === picked.deleted : !hit?.line || l.n === hit.line)))
  const pointed = hit?.line && !picked ? {from: hit.line, to: hit.to || hit.line, deleted: hit.deleted} : undefined
  return <div className="code" role="region" aria-label={label} ref={box}><div className="rows" onMouseDown={press} onKeyDown={onKeyDown}>
    {lines.map((l, i) => <Fragment key={i}>{l.kind === 'h' ? <div className="h">{l.text}</div>
      : <Row line={l} colours={colours[i]} stop={i === stop} look={[within(l, picked) && 'picked', within(l, pointed) && 'hit',
        commented.has(commentKey({path, turn, line: l.n, deleted: l.kind === 'd'})) && 'hasc'].filter(Boolean).join(' ')}/>}
      {i === last && doing !== 'drag' && (doing === 'write'
        ? <CommentBubble className="onlines" label={say('{path}:{n} 댓글', {path, n: range!})} where={range} close={done}
          save={text => { add({path, turn, line: picked!.from, to: picked!.to > picked!.from ? picked!.to : undefined, deleted: picked!.deleted, quote: lines.filter(l => within(l, picked)).map(l => l.text).join('\n'), text}); done() }}/>
        : <div className="linebar"><button type="button" className="btn" onClick={() => setDoing('write')}><Icon name="comment"/>{say('댓글')}</button>
          {canPut && <button type="button" className="btn" title={tip(say('입력창에 넣기'), 'quote')} onClick={() => { mention('@' + path + ':' + range); done() }}><Icon name="quote"/>{say('입력창에 넣기')}</button>}</div>)}
    </Fragment>)}</div></div>
}
