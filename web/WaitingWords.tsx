import { useEffect, useEffectEvent, useRef, useState, type KeyboardEvent } from 'react'
import { conversationEndpoint, errorText, request } from './api'
import type { Again, View, Waiting } from './conversation'
import { Icon, IconButton } from './icons'
import { soon } from './detail'
import { firstWords, oneLine } from './Secret'
import { OrderHandle, reordered } from './SettingsControls'
import { say } from './text'
import { toast } from './Toast'
import { PickTime } from './When'

type Change = (seq: number, change: Record<string, unknown>) => Promise<unknown>

/** The words that wait to go, over the message box. Pressed they are changed in place, and the handle moves them. Those that
 * go at a time stand under the others, the earliest first. What cannot be put back where it was, because it has gone meanwhile, is kept with `keep`. */
export function WaitingWords({view, refresh, fail, keep}: {view: View; refresh: () => void; fail: (error: string) => void; keep: (words: Again) => void}) {
  const {id, waiting} = view, [moved, setMoved] = useState<{of: Waiting[]; words: Waiting[]}>()
  // What was moved shows in its new place until the server tells of it.
  const all = moved?.of === waiting ? moved.words : waiting, words = all.filter(w => !w.at), timed = all.filter(w => w.at).sort((a, b) => a.at!.localeCompare(b.at!))
  const [timing, setTiming] = useState<Waiting>()
  const [editing, setEditing] = useState<number>(), [busy, setBusy] = useState(0)
  const list = useRef<HTMLDivElement>(null), queue = useRef<Promise<unknown>>(Promise.resolve())
  const path = conversationEndpoint(id) + '/words'
  // One after another: words can only change places once none of them is being changed.
  const put = (path: string, body: object) => queue.current = queue.current.catch(() => {}).then(() => request(path, body, undefined, 'PUT', true))
  const change: Change = (seq, change) => put(path + '/' + seq, change)
  async function act(seq: number, to: {delivery: string} | {at: string}) {
    setBusy(seq)
    fail('')
    try { await change(seq, to) } catch (e) { fail(errorText(e)) }
    finally { setBusy(0); refresh() }
  }
  async function move(from: number, to: number) {
    const next = reordered(words, from, to)
    setMoved({of: waiting, words: [...next.map((word, i) => ({...word, seq: words[i].seq})), ...timed]})
    fail('')
    try { await put(path, {order: next.map(word => word.seq)}) }
    catch (e) { setMoved(undefined); fail(errorText(e)) }
    finally { refresh() }
  }
  function end(seq: number, body: string, focus: boolean) {
    setEditing(now => now === seq ? undefined : now)
    setMoved({of: waiting, words: all.map(word => word.seq === seq ? {...word, ...word.again ? {again: {...word.again, text: body}} : {body}} : word)})
    refresh()
    if (focus) requestAnimationFrame(() => list.current?.querySelector<HTMLElement>(`[data-word="${seq}"] .wt`)?.focus())
  }
  const said = (word: Waiting) => editing === word.seq ? <WordEdit word={word} change={change} keep={keep} fail={fail} end={(body, focus) => end(word.seq, body, focus)}/>
    : <button type="button" className="wt" title={firstWords(word.body)} aria-label={say('기다리는 말 고치기') + ' · ' + oneLine(word.body)} disabled={busy === word.seq} onClick={() => { fail(''); setEditing(word.seq) }}>
      {oneLine(word.body)}{word.images.length > 0 && ' · ' + say('이미지 {n}', {n: word.images.length})}{word.files.length > 0 && ' · ' + say('파일 {n}', {n: word.files.length})}</button>
  const withdraw = ({seq}: Waiting) => <IconButton name="undo" label={say('거두기')} disabled={busy === seq} onClick={() => void act(seq, {delivery: 'withdrawn'})}/>
  return <div className="waiting" role="list" aria-label={say('전달 대기')} ref={list}>{words.map((word, i) =>
    <div role="listitem" className="wrow" key={word.seq} data-word={word.seq} data-order-row={words.length > 1 || undefined}>
      {words.length > 1 ? <OrderHandle label={say('{n}번째로 기다리는 말의 순서 바꾸기', {n: i + 1})} index={i} count={words.length} move={(from, to) => void move(from, to)}/> : <i className="dot neu s6 ring"/>}
      {said(word)}
      <span role="group" className="when" aria-label={say('전달 시점')}>{([['now', say('바로')], ['later', say('끝나면')]] as const).map(([value, label]) =>
        <button type="button" key={value} className={'fchip' + (word.delivery === value ? ' cur' : '')} aria-pressed={word.delivery === value} disabled={busy === word.seq}
          onClick={() => { if (word.delivery !== value) void act(word.seq, {delivery: value}) }}>{label}</button>)}</span>
      {withdraw(word)}
    </div>)}
    {timed.map(word => <div role="listitem" className={'wrow timed' + (word.missed ? ' missed' : '')} key={word.seq} data-word={word.seq}><Icon name="record"/>{said(word)}
      <button type="button" className={'word-time' + (word.missed ? ' missed' : '')} title={say('때 고치기')} disabled={busy === word.seq} onClick={() => setTiming(word)}>{word.missed ? say('{when}이 지났습니다', {when: soon(word.at!)}) : say('{when}에 보냄', {when: soon(word.at!)})}</button>
      {word.missed ? <button type="button" className="btn" disabled={busy === word.seq} onClick={() => void act(word.seq, {delivery: 'now'})}>{say('지금 보내기')}</button>
        : <IconButton name="send" label={say('지금 보내기')} disabled={busy === word.seq} onClick={() => void act(word.seq, {delivery: 'now'})}/>}
      {withdraw(word)}</div>)}
    {timing && <PickTime title={say('때 고치기')} at={timing.at} pick={at => void act(timing.seq, {at})} close={() => setTiming(undefined)}/>}</div>
}

/** A word stays put as long as the person types: the server hears of it every few seconds, and after a minute without a key it goes on with what it says. */
const idle = 60_000, tell = 10_000

function WordEdit({word, change, keep, fail, end}: {
  word: Waiting; change: Change; keep: (words: Again) => void; fail: (error: string) => void; /** body: what it says now. focus: the person goes on in the row. */ end: (body: string, focus: boolean) => void
}) {
  // Comments that stand before the words stay as they are.
  const [{text: was, comments}] = useState(word.again ?? {text: word.body, comments: []})
  const [text, setText] = useState(was), [touch] = useState(() => matchMedia('(pointer: coarse)').matches)
  const over = useRef(false), typed = useRef(text), told = useRef(0), due = useRef(0), box = useRef<HTMLTextAreaElement>(null)
  // The words as they were when this began: the list is read again meanwhile.
  const [{seq, body: whole, images, files}] = useState(word)
  const finish = useEffectEvent(async (save: boolean, focus = false) => {
    if (over.current) return
    over.current = true
    clearTimeout(due.current)
    const next = save && (typed.current.trim() || images.length || files.length || comments.length) ? typed.current : was
    let body = next
    try { await change(seq, {was: whole, text: next === was ? whole : next}) }
    catch (e) {
      body = was
      if (next === was) fail(errorText(e))
      else {
        keep({text: next, comments})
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
