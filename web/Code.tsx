import { Fragment, memo, useEffect, useEffectEvent, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { tip } from './actions'
import { pairsOf, placesIn } from './comparison'
import { painted, useChangeColours, type Piece } from './colours'
import { Icon } from './icons'
import type { Spot } from './Pin'
import { offerLines } from './selection'
import { say } from './text'
import { useBeside, type Bounds } from './useBeside'
import { usePicked, type Picked } from './usePicked'

/** A comment sent ahead of the next words: on lines of the file or change view, on a canvas frame or another picture (canvas or
 * picture names it, at says where on it; path and line are then empty), on words selected anywhere (only quote, and no text when they are just quoted; of names the conversation when they are an answer in another, plan the version of the plan they are of; with pick the text is what the person picked in picture, a drawing with that event; with page the words are of that page of the browser) or on a file
 * of a change (without a line; the words after it say what of it). sent: it went with words before, and is here to be sent again. range is '' outside the change view, which compares it;
 * deleted marks lines the change removed, numbered as they were before the change. */
export interface PanelComment { path: string; line: number; to?: number; range: string; deleted?: boolean; quote: string; text: string; canvas?: string; picture?: string; at?: Spot; of?: string; side?: boolean; plan?: number; pick?: number; page?: OfPage; sent?: boolean }
/** Something of a page of the browser: what the person picked there, or what went wrong. */
export interface OfPage { at: string; local?: boolean; errors?: boolean; code: string }
/** The line a comment or a link points at, or the lines up to another: their numbers on one side of a change. */
export interface LineHit { line: number; to?: number; deleted?: boolean }
export const commentKey = (c: Pick<PanelComment, 'path' | 'line' | 'range' | 'deleted' | 'canvas' | 'plan'> & {quote?: string}) =>
  c.plan ? 'plan' + c.plan + '\n' + c.quote : [c.range, c.path, c.line, c.deleted ? 'd' : '', c.canvas ?? ''].join('\n')
/** The numbers of one line or more, as an address writes them. */
export const rangeOf = (from: number, to = 0) => from + (to > from ? '-' + to : '')
export type AddComment = (comment: PanelComment) => void

/** One shown line: n is the line number a comment refers to and old the one it had before the change; kind a/d marks added and
 * deleted lines, h what is said between them; words are the parts of it that differ from the line on the other side. */
export interface CodeLine { n: number; old?: number; kind: '' | 'a' | 'd' | 'h'; text: string; words?: [from: number, to: number][] }
/** Lines that stand together, with what is over them: those of a hunk, or some that lie between two. */
export interface Part { key: string | number; from: number; to: number; hunk?: boolean; over?: ReactNode }

const signs = {'': ' ', a: '+', d: '−', h: ''}

/** A small box to write a comment in, in the page or floating by what it is about. */
export function CommentBubble({label, where, className = '', at, stand = 'under', save, close}: {
  label: string; where?: string; className?: string; /** What it is about, in the box that holds both. */ at?: Bounds; stand?: 'over' | 'under'; save: (text: string) => void; close: () => void
}) {
  const [text, setText] = useState(''), box = useRef<HTMLDivElement>(null), field = useRef<HTMLTextAreaElement>(null)
  useBeside(box, at, stand)
  // Not before it is in its place: a phone moves the page by where the field is at that moment, to keep it over the keyboard.
  useLayoutEffect(() => field.current!.focus(), [])
  const send = () => text.trim() ? save(text.trim()) : close()
  return <div ref={box} className={'cbubble ' + className} role="group" aria-label={label}>
    <textarea ref={field} aria-label={say('댓글')} placeholder={say('댓글')} value={text} onChange={e => setText(e.target.value)}
      onKeyDown={e => {
        if (e.key === 'Escape') { e.preventDefault(); close() }
        else if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) { e.preventDefault(); send() }
      }}/>
    <div className="row"><span className="dim">{where}</span>
      <button className="btn" onClick={close}>{say('취소')}</button>
      <button className="btn primary" disabled={!text.trim()} onClick={send}>{say('댓글')}</button></div></div>
}

const within = (l: CodeLine, range?: {from: number; to: number; deleted?: boolean}) => !!range && l.kind !== 'h' && l.n >= range.from && l.n <= range.to && (l.kind === 'd') === !!range.deleted

/** The words of a line in its colours. The ones that a change differs in are marked, and those that are looked for, of which `here` begins the one in turn. */
function drawn({text, words}: CodeLine, colours?: Piece[], find = '', here?: number) {
  const found = placesIn(text, find)
  if (!words && !found.length) return painted(text, colours)
  const cuts = [...new Set([0, text.length, ...words?.flat() ?? [], ...found.flatMap(at => [at, at + find.length])])].sort((a, b) => a - b)
  return cuts.slice(1).map((to, i) => {
    const from = cuts[i], part = painted(text.slice(from, to), colours, from), at = found.find(at => at <= from && from < at + find.length)
    const word = words?.some(([a, b]) => a <= from && from < b) ? <i className="dw">{part}</i> : part
    return at === undefined ? <Fragment key={from}>{word}</Fragment> : <mark key={from} className={at === here ? 'here' : undefined}>{word}</mark>
  })
}

/** A line, or one side of it in two columns. Many of them stand on a page, so one is drawn again only when something about it changes. */
const Row = memo(function Row({line, colours, look, stop, side, find, here}: {
  line: CodeLine; colours?: Piece[]; look: string; stop: boolean; side?: 'was' | 'is'; find?: string; here?: number
}) {
  const twin = side === 'was' && line.kind === ''
  return <div className={['l', line.kind, look].filter(Boolean).join(' ')}>
    <button type="button" className={twin ? 'n twin' : 'n'} data-n={line.n} tabIndex={stop && !twin ? 0 : -1} aria-label={say('{n}번째 줄 고르기', {n: line.n})}>{twin ? line.old : line.n}</button>
    {!side && <span className="sg">{signs[line.kind]}</span>}<span>{drawn(line, colours, find, here)}</span></div>
})

/** Code with line numbers. A press on a number takes the line, a drag or Shift more of them, to comment on or to name in the message. */
export function CodeLines({path, range = '', text, lines: given, parts, under, two, language, hit, find, commented, add, mention, label}: {
  path: string; /** What a change compares. */ range?: string
  /** The text of a file, or else the lines of a change. */
  text?: string; lines?: CodeLine[]
  /** How they stand together; without it they are one. */
  parts?: Part[]
  /** What stands under a line. */
  under?: ReadonlyMap<CodeLine, ReactNode>
  /** Shows what was beside what is. */
  two?: boolean
  language: string; hit?: LineHit
  /** Words to mark in them, and the ones in turn, by their line and where in it they begin. */
  find?: {words: string; here?: {line: CodeLine; from: number}}
  commented: Set<string>; label: string
  /** Without them the lines are only to be read. */
  add?: AddComment; mention?: (words: string) => void
}) {
  const lines = useMemo(() => given ?? (text ?? '').replace(/\n$/, '').split('\n').map((text, i): CodeLine => ({n: i + 1, kind: '', text})), [given, text])
  const colours = useChangeColours(lines, language)
  const box = useRef<HTMLDivElement>(null)
  const {picked, dragged, drop, keys} = usePicked(box), [writing, write] = useState<Picked>()
  useLayoutEffect(() => {
    // Scroll the panel body only: scrollIntoView would also move the page and the phone sheet.
    const row = hit?.line ? box.current?.querySelector<HTMLElement>('.l.hit') : null
    const body = row?.closest<HTMLElement>('.pbody')
    if (row && body) body.scrollTop = row.getBoundingClientRect().top - body.getBoundingClientRect().top + body.scrollTop - body.clientHeight / 2
  }, [hit?.line, hit?.deleted, lines])

  const last = picked ? lines.findLastIndex(l => within(l, picked)) : -1, numbers = picked && rangeOf(picked.from, picked.to)
  const put = useEffectEvent(() => { mention?.('@' + path + ':' + numbers); drop() })
  const canPut = !!picked && !picked.deleted
  useEffect(() => canPut ? offerLines(() => put()) : undefined, [canPut])
  const comment = (text: string, {from, to, deleted}: Picked) => {
    add?.({path, range, line: from, to: to > from ? to : undefined, deleted, quote: lines.filter(l => within(l, picked)).map(l => l.text).join('\n'), text})
    drop()
  }
  const stop = !add ? -1 : Math.max(0, lines.findIndex(l => l.kind !== 'h' && (picked ? l.n === picked.at && (l.kind === 'd') === picked.deleted : !hit?.line || l.n === hit.line)))
  const pointed = hit?.line && !picked ? {from: hit.line, to: hit.to || hit.line, deleted: hit.deleted} : undefined
  const row = (i: number, side?: 'was' | 'is') => {
    const l = lines[i]
    return <Row key={side} line={l} side={side} colours={colours[i]} stop={i === stop} find={find?.words} here={find?.here?.line === l ? find.here.from : undefined}
      look={[within(l, picked) && 'picked', within(l, pointed) && 'hit', commented.has(commentKey({path, range, line: l.n, deleted: l.kind === 'd'})) && 'hasc'].filter(Boolean).join(' ')}/>
  }
  const rows = ({from, to}: {from: number; to: number}) => (two ? pairsOf(lines, from, to) : lines.slice(from, to).map((_, i) => [from + i] as [number])).map(([a, b]) => {
    const l = lines[a ?? b!], was = a !== undefined, is = b !== undefined
    return <Fragment key={l.kind === 'h' ? 'h' + a : l.kind + l.n}>{l.kind === 'h' ? <div className="h">{l.text}</div> : !two ? row(a!)
      : <div className="pair">{was ? row(a, 'was') : <div className="l nil"/>}{is ? row(b, 'is') : <div className="l nil"/>}</div>}
      {under?.get(lines[b ?? a!])}
      {picked && last >= 0 && (a === last || b === last) && !dragged && (writing === picked
        ? <CommentBubble className="onlines" label={say('{path}:{n} 댓글', {path, n: numbers!})} where={numbers} close={drop} save={text => comment(text, picked)}/>
        : <div className="linebar"><button type="button" className="btn" onClick={() => write(picked)}><Icon name="comment"/>{say('댓글')}</button>
          {canPut && <button type="button" className="btn" title={tip(say('입력창에 넣기'), 'quote')} onClick={() => { mention?.('@' + path + ':' + numbers); drop() }}><Icon name="quote"/>{say('입력창에 넣기')}</button>}</div>)}</Fragment>
  })
  return <div className={two ? 'code two' : 'code'} role="region" aria-label={label} ref={box}><div className="rows" {...add && keys}>
    {parts ? parts.map(part => <div key={part.key} className={part.hunk ? 'hk' : undefined}>{part.over}{rows(part)}</div>) : rows({from: 0, to: lines.length})}</div></div>
}
