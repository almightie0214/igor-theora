import { useContext, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { errorText, isRunning, request, roleName, taskEndpoint, type Task } from './api'
import { Folded } from './Chat'
import { Packed } from './ChatLines'
import { SpentLine } from './AnswerFoot'
import type { Item, Spent } from './conversation'
import { timeOf, type Session } from './detail'
import { CopyButton, Icon, IconButton } from './icons'
import { Loading } from './Loading'
import { Markdown } from './Markdown'
import { Leads } from './open'
import { Output } from './Output'
import { usePreferences } from './preferences'
import { hideSecrets } from './Secret'
import { Steps } from './Steps'
import { say } from './text'
import { toast } from './Toast'
import { sessionPath } from './transcript'
import { useRead } from './useRead'
import './talk.css'

interface Read { items: Item[]; next: number }

/** What one session of a Task said and did so far. Only what can still change is read again. */
function useTalk(path: string, version: string | number) {
  const read = useMemo(() => {
    let kept: Read = {items: [], next: 0}
    return async (_: string, body?: unknown, signal?: AbortSignal) => {
      const {next} = kept, now = await request<Read>(path + '/talk?from=' + next, body, signal)
      return kept = {items: [...kept.items.filter(it => it.id < next), ...now.items], next: now.next}
    }
  }, [path])
  return useRead(path, version, read as typeof request<Read>)
}

/** Puts calls that follow each other in one list, and under the last answer of a stretch of work what it took. */
function rowsOf(items: Item[], ended: boolean, hideThoughts: boolean) {
  const rows: Item[] = [], took = new Map<Item, Spent>()
  let spent: Spent | undefined, since = '', answer: Item | undefined
  const close = (at: string) => {
    if (spent && answer) took.set(answer, {...spent, ms: Date.parse(at) - Date.parse(since)})
    spent = answer = undefined; since = ''
  }
  for (const it of items) {
    since ||= it.recorded_at
    if (it.spent) {
      const {new_input, cached_input, output} = spent ?? {new_input: 0, cached_input: 0, output: 0}
      spent = {...it.spent, new_input: new_input + it.spent.new_input, cached_input: cached_input + it.spent.cached_input, output: output + it.spent.output}
    } else if (it.kind === 'done') close(it.recorded_at)
    else {
      const calls = it.calls?.filter(c => !hideThoughts || c.kind !== 'think'), last = rows.at(-1)
      if (calls && last?.calls) last.calls!.push(...calls)
      else if (!calls || calls.length) rows.push(calls ? {...it, calls} : it)
      if (it.kind === 'assistant') answer = it
    }
  }
  if (ended && items.length) close(items.at(-1)!.recorded_at)
  return {rows, took}
}

/** All of what the session was told, or of the notes a compaction left. */
function Whole({path}: {path: string}) {
  const read = useRead<{output: string}>(path, 0)
  if (read?.error) return <span role="alert">{read.error}</span>
  return read?.data ? <div className="wkc"><Output text={read.data.output}/></div> : null
}
function Told({item, name, path}: {item: Item; name: string; path: string}) {
  const [open, setOpen] = useState(false)
  return <div className="wkbox"><div className="wkr"><button type="button" className="wk" aria-expanded={open} onClick={() => setOpen(!open)}><Icon name="inbox"/><span className="wv">{name}</span>
    {!open && <code>{hideSecrets(item.text ?? '')}</code>}</button></div>{open && <div className="wkb"><Whole path={path}/></div>}</div>
}

const Word = ({from, at, text}: {from: string; at: string; text: string}) => <div className="msg me"><span className="message-meta">
  <time dateTime={at}>{timeOf(at)}</time><b>{from}</b></span><div><Folded><Markdown text={text}/></Folded></div></div>

/** Holds words of a Task. The files they name are in its copy of the project, which no panel opens. */
export function WordsOnly({children}: {children: ReactNode}) {
  const {go, write} = useContext(Leads), leads = useMemo(() => ({go, write}), [go, write])
  return <Leads value={leads}>{children}</Leads>
}

/** What a session of a Task was told, wrote and did, as a conversation shows it. words are what the orchestrator gave the piece to do. */
export function Talk({task, s, version, words, changes}: {task: string; s: Session; version: number; words?: string; changes?: () => void}) {
  const path = sessionPath(task, s), read = useTalk(path, s.ended_at || version), {think} = usePreferences()
  const items = read?.data?.items, ended = !!s.ended_at
  const {rows, took} = useMemo(() => rowsOf(items ?? [], ended, think === 'hide'), [items, ended, think])
  const box = useRef<HTMLDivElement>(null), bottom = useRef(true)
  const body = () => box.current!.closest<HTMLElement>('.pbody')!
  useEffect(() => {
    const view = body(), scrolled = () => { bottom.current = view.scrollHeight - view.clientHeight - view.scrollTop < 24 }
    view.addEventListener('scroll', scrolled, {passive: true})
    return () => view.removeEventListener('scroll', scrolled)
  }, [])
  useLayoutEffect(() => { if (items && bottom.current) body().scrollTop = body().scrollHeight }, [items])
  const place = {steps: path + '/steps', folder: '', changes}
  const drawn = (it: Item): ReactNode => {
    const whole = place.steps + '/' + it.id
    switch (it.kind) {
      case 'brief': return <>{words && <Word from={roleName('orchestrator')} at={it.recorded_at} text={words}/>}<Told item={it} name={say('시작할 때 받은 것')} path={whole}/></>
      case 'harness': return <Told item={it} name={say('하네스가 보냄')} path={whole}/>
      case 'said': return <Word from={roleName('orchestrator')} at={it.recorded_at} text={it.text ?? ''}/>
      case 'human': return <Word from={say('나')} at={it.recorded_at} text={it.text ?? ''}/>
      case 'compact': return <Packed item={it}><Whole path={whole}/></Packed>
      case 'tools': return <Steps calls={it.calls!} place={place}/>
      default: return <div className="msg"><Markdown text={it.text ?? ''}/><span className="message-meta"><span className="told-of"><time dateTime={it.recorded_at}>{timeOf(it.recorded_at)}</time>
        {took.has(it) && <SpentLine spent={took.get(it)!} model/>}</span><CopyButton text={it.text ?? ''} label={say('답변 복사')}/></span></div>
    }
  }
  return <WordsOnly><div className="talk" ref={box}>{read?.error && <div role="alert" className="interp">{read.error}</div>}
    {!read && <Loading/>}{items && !rows.length && <p className="dim">{say('아직 한 일이 없습니다')}</p>}
    {rows.map(it => <div key={it.id}>{drawn(it)}</div>)}</div></WordsOnly>
}

/** Words of the person to the orchestrator of a Task, which passes on what a piece needs of them. */
export function TellTask({task}: {task: Task}) {
  const [open, setOpen] = useState(false), [text, setText] = useState(''), [busy, setBusy] = useState(false), [error, setError] = useState('')
  // A Task that is over takes no more words.
  if (task.archived || task.end_reason === 'passed' || task.end_reason === 'no_progress') return null
  async function send() {
    if (busy || !text.trim()) return
    setBusy(true); setError('')
    try {
      await request(taskEndpoint(task.id) + '/messages', {text})
      setText(''); setOpen(false)
      toast(isRunning(task) ? say('총괄 모델에게 전했습니다') : say('다음에 시작할 때 총괄 모델에게 전합니다'))
    } catch (err) { setError(errorText(err)) }
    finally { setBusy(false) }
  }
  return <div className="tell-task">{open ? <form onSubmit={e => { e.preventDefault(); void send() }} onKeyDown={e => { if (e.key === 'Escape' && !text) { e.stopPropagation(); setOpen(false) } }}>
    <input autoFocus value={text} onChange={e => setText(e.target.value)} placeholder={say('총괄 모델에게 말하기')} aria-label={say('총괄 모델에게 말하기')}/>
    <IconButton name="send" label={say('보내기')} disabled={busy || !text.trim()} onClick={() => void send()}/></form>
    : <button type="button" onClick={() => setOpen(true)}><Icon name="comment"/>{say('총괄 모델에게 말하기')}</button>}
    {error && <div role="alert" className="input-error">{error}</div>}</div>
}
