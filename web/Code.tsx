import { useLayoutEffect, useMemo, useRef, useState, type CSSProperties } from 'react'
import { painted, useChangeColours } from './colours'
import { Icon } from './icons'
import { say } from './text'

/** A comment sent ahead of the next words: on one line of the file or change view, on a canvas frame (canvas names it;
 * path and line are then empty) or on words selected anywhere (only quote, and no text when they are just quoted).
 * turn is '' in the file view; deleted marks a line the change removed, numbered as it was before the change. */
export interface PanelComment { path: string; line: number; turn: string; deleted?: boolean; quote: string; text: string; canvas?: string }
/** The line a comment or a link points at, or the lines up to another: their numbers on one side of a change. */
export interface LineHit { line: number; to?: number; deleted?: boolean }
export const commentKey = (c: {path: string; line: number; turn: string; deleted?: boolean; canvas?: string}) => [c.turn, c.path, c.line, c.deleted ? 'd' : '', c.canvas ?? ''].join('\n')
export type AddComment = (comment: PanelComment) => void

/** One shown line: n is the line number a comment refers to; kind a/d marks added and deleted lines, h a hunk header. */
export interface CodeLine { n: number; kind: '' | 'a' | 'd' | 'h'; text: string }

const signs = {'': ' ', a: '+', d: '−', h: ''}

/** A small box to write a comment in, over what it is about. */
export function CommentBubble({label, where, className = '', style, save, close}: {
  label: string; where?: string; className?: string; style: CSSProperties; save: (text: string) => void; close: () => void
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

export function CodeLines({path, turn, text, lines: given, language, hit, commented, add, label}: {
  path: string; turn: string
  /** The text of a file, or else the lines of a change. */
  text?: string; lines?: CodeLine[]
  language: string; hit?: LineHit; commented: Set<string>; add: AddComment; label: string
}) {
  const lines = useMemo(() => given ?? (text ?? '').replace(/\n$/, '').split('\n').map((text, i): CodeLine => ({n: i + 1, kind: '', text})), [given, text])
  const colours = useChangeColours(lines, language)
  const at = (l: CodeLine) => ({path, turn, line: l.n, deleted: l.kind === 'd'})
  const box = useRef<HTMLDivElement>(null)
  const [open, setOpen] = useState<{line: CodeLine; top: number}>()
  useLayoutEffect(() => {
    // Scroll the panel body only: scrollIntoView would also move the page and the phone sheet.
    const row = hit?.line ? box.current?.querySelector<HTMLElement>('.l.hit') : null
    const body = row?.closest<HTMLElement>('.pbody')
    if (row && body) body.scrollTop = row.getBoundingClientRect().top - body.getBoundingClientRect().top + body.scrollTop - body.clientHeight / 2
  }, [hit?.line, hit?.deleted, lines])
  function start(line: CodeLine, row: HTMLElement) {
    const body = row.closest('.pbody')!
    setOpen({line, top: row.getBoundingClientRect().bottom - body.getBoundingClientRect().top + body.scrollTop + 2})
  }
  return <>
    <div className="code" role="region" aria-label={label} ref={box}><div className="rows">{lines.map((l, i) => l.kind === 'h'
      ? <div className="h" key={i}>{l.text}</div>
      : <div key={i} className={['l', l.kind, l.n === hit?.line && (l.kind === 'd') === !!hit.deleted ? 'hit' : '', commented.has(commentKey(at(l))) ? 'hasc' : ''].join(' ')}>
        <button className="cadd" title={say('이 줄에 댓글')} aria-label={say('{path} {n}줄에 댓글', {path, n: l.n})} onClick={e => start(l, e.currentTarget.parentElement!)}><Icon name="plus"/></button>
        <span className="n">{l.n}</span><span>{signs[l.kind]}</span><span>{painted(l.text, colours[i])}</span></div>)}</div></div>
    {open && <CommentBubble key={open.line.kind + open.line.n} style={{top: open.top}} label={say('{path}:{n} 댓글', {path, n: open.line.n})} where={path + ':' + open.line.n}
      save={text => { add({...at(open.line), quote: open.line.text, text}); setOpen(undefined) }} close={() => setOpen(undefined)}/>}
  </>
}
