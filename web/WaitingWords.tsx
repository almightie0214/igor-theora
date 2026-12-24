import { useEffect, useEffectEvent, useRef, useState, type KeyboardEvent } from 'react'
import { conversationEndpoint, errorText, request } from './api'
import type { View, Waiting } from './conversation'
import { IconButton } from './icons'
import { firstWords, oneLine } from './Secret'
import { OrderHandle, reordered } from './SettingsControls'
import { say } from './text'
import { toast } from './Toast'

type Change = (seq: number, change: Record<string, unknown>) => Promise<unknown>

/** The words that wait to go, over the message box. Pressed they are changed in place, and the handle moves them. What
 * cannot be put back where it was, because it has gone meanwhile, is kept with `keep`. */
export function WaitingWords({view, refresh, fail, keep}: {view: View; refresh: () => void; fail: (error: string) => void; keep: (text: string) => void}) {
  const {id, waiting} = view, [moved, setMoved] = useState<{of: Waiting[]; words: Waiting[]}>()
  // What was moved shows in its new place until the server tells of it.
  const words = moved?.of === waiting ? moved.words : waiting
  const [editing, setEditing] = useState<number>(), [busy, setBusy] = useState(0)
  const list = useRef<HTMLDivElement>(null), queue = useRef<Promise<unknown>>(Promise.resolve())
  const path = conversationEndpoint(id) + '/words'
  // One after another: words can only change places once none of them is being changed.
  const put = (path: string, body: object) => queue.current = queue.current.catch(() => {}).then(() => request(path, body, undefined, 'PUT', true))
  const change: Change = (seq, change) => put(path + '/' + seq, change)
  async function act(seq: number, delivery: string) {
    setBusy(seq)
    fail('')
    try { await change(seq, {delivery}) } catch (e) { fail(errorText(e)) }
    finally { setBusy(0); refresh() }
  }
  async function move(from: number, to: number) {
    const next = reordered(words, from, to)
    setMoved({of: waiting, words: next.map((word, i) => ({...word, seq: words[i].seq}))})
    fail('')
    try { await put(path, {order: next.map(word => word.seq)}) }
    catch (e) { setMoved(undefined); fail(errorText(e)) }
    finally { refresh() }
  }
  function end(seq: number, body: string, focus: boolean) {
    setEditing(now => now === seq ? undefined : now)
    setMoved({of: waiting, words: words.map(word => word.seq === seq ? {...word, body} : word)})
    refresh()
    if (focus) requestAnimationFrame(() => list.current?.querySelector<HTMLElement>(`[data-word="${seq}"] .wt`)?.focus())
  }
  return <div className="waiting" role="list" aria-label={say('전달 대기')} ref={list}>{words.map((word, i) =>
    <div role="listitem" className="wrow" key={word.seq} data-word={word.seq} data-order-row={words.length > 1 || undefined}>
      {words.length > 1 ? <OrderHandle label={say('{n}번째로 기다리는 말의 순서 바꾸기', {n: i + 1})} index={i} count={words.length} move={(from, to) => void move(from, to)}/> : <i className="dot neu s6 ring"/>}
      {editing === word.seq ? <WordEdit word={word} change={change} keep={keep} fail={fail} end={(body, focus) => end(word.seq, body, focus)}/>
        : <button type="button" className="wt" title={firstWords(word.body)} aria-label={say('기다리는 말 고치기') + ' · ' + oneLine(word.body)} disabled={busy === word.seq} onClick={() => { fail(''); setEditing(word.seq) }}>
          {oneLine(word.body)}{word.images.length > 0 && ' · ' + say('이미지 {n}', {n: word.images.length})}{word.files.length > 0 && ' · ' + say('파일 {n}', {n: word.files.length})}</button>}
      <span role="group" className="when" aria-label={say('전달 시점')}>{([['now', say('바로')], ['later', say('끝나면')]] as const).map(([value, label]) =>
        <button type="button" key={value} className={'fchip' + (word.delivery === value ? ' cur' : '')} aria-pressed={word.delivery === value} disabled={busy === word.seq}
          onClick={() => { if (word.delivery !== value) void act(word.seq, value) }}>{label}</button>)}</span>
      <IconButton name="undo" label={say('거두기')} disabled={busy === word.seq} onClick={() => void act(word.seq, 'withdrawn')}/>
    </div>)}</div>
}

/** A word stays put as long as the person types: the server hears of it every few seconds, and after a minute without a key it goes on with what it says. */
const idle = 60_000, tell = 10_000

function WordEdit({word, change, keep, fail, end}: {
  word: Waiting; change: Change; keep: (text: string) => void; fail: (error: string) => void; /** body: what it says now. focus: the person goes on in the row. */ end: (body: string, focus: boolean) => void
}) {
  const [text, setText] = useState(word.body), [touch] = useState(() => matchMedia('(pointer: coarse)').matches)
  const over = useRef(false), typed = useRef(text), told = useRef(0), due = useRef(0), box = useRef<HTMLTextAreaElement>(null)
  // The words as they were when this began: the list is read again meanwhile.
  const [{seq, body: was, images, files}] = useState(word)
  const finish = useEffectEvent(async (save: boolean, focus = false) => {
    if (over.current) return
    over.current = true
    clearTimeout(due.current)
    const next = save && (typed.current.trim() || images.length || files.length) ? typed.current : was
    let body = next
    try { await change(seq, {was, text: next}) }
    catch (e) {
      body = was
      if (next === was) fail(errorText(e))
      else {
        keep(next)
        toast((e as {status?: number}).status === 409 ? say('더는 기다리지 않는 말이라 고친 글을 입력창에 두었습니다') : errorText(e))
      }
    }
    end(body, focus)
  })
  const stay = useEffectEvent(() => {
    clearTimeout(due.current)
    due.current = window.setTimeout(() => finish(true), idle)
    if (Date.now() - told.current < tell) return
    told.current = Date.now()
    change(seq, {rewording: true}).catch(e => {
      // It has gone: what was typed since is not lost with it.
      if (typed.current !== was) return finish(true)
      over.current = true
      clearTimeout(due.current)
      fail(errorText(e))
      end(was, false)
    })
  })
  useEffect(() => {
    const at = box.current!, leave = () => void finish(true)
    stay()
    at.focus()
    at.setSelectionRange(at.value.length, at.value.length)
    window.addEventListener('pagehide', leave)
    return () => { window.removeEventListener('pagehide', leave); leave() }
  }, [])
  function press(e: KeyboardEvent) {
    if (e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229) return
    const save = e.key === 'Enter' && !e.shiftKey && !touch
    if (!save && e.key !== 'Escape') return
    e.preventDefault()
    void finish(save, true)
  }
  const button = (name: 'check' | 'close', label: string, save: boolean) => <IconButton name={name} label={label} onClick={() => void finish(save)}/>
  return <>
    <textarea ref={box} rows={1} aria-label={say('기다리는 말 고치기')} value={text} onKeyDown={press}
      onChange={e => { setText(typed.current = e.target.value); stay() }}
      // Another window of the computer in front leaves this one as it is.
      onBlur={e => { if (document.activeElement !== e.currentTarget) void finish(true) }}/>
    {touch && <span className="done" onMouseDown={e => e.preventDefault()}>{button('check', say('저장'), true)}{button('close', say('그만두기'), false)}</span>}
  </>
}
