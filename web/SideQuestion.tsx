import { useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore, type KeyboardEvent, type ReactNode } from 'react'
import { Under } from './actions'
import { SpentLine } from './AnswerFoot'
import { conversationEndpoint, conversationPath, errorText, panelPath, request } from './api'
import { ChatError } from './ChatError'
import { chatModels, companyLimits, looseModel, ModelList, type ChatModels, type Target } from './ChatModel'
import type { PanelComment } from './Code'
import { commentLine, commentWords } from './comments'
import type { Item, Spent, View } from './conversation'
import { timeOf } from './detail'
import { draftOf, hasWords, useDraft, type Draft } from './draft'
import { DraftArea } from './DraftArea'
import { CopyButton, Icon, IconButton } from './icons'
import { Loading } from './Loading'
import { Markdown } from './Markdown'
import { modelLabel } from './models'
import { Leads } from './open'
import { readPage, settle } from './page'
import { Permission } from './Permission'
import { Pick } from './Pick'
import { usePreferences } from './preferences'
import { VisualFigure } from './Render'
import { firstWords, oneLine } from './Secret'
import type { Around } from './Side'
import { swapItem } from './tabs'
import { say } from './text'
import { toastFailure } from './Toast'
import { useChat } from './useChat'
import { ReplyTail } from './ReplyTail'
import './side-question.css'

/** What the person wrote of a question that is not asked yet. This window alone keeps it, one for each conversation. */
interface Unasked { text: string; comments: PanelComment[]; model?: Target }
const nothing: Unasked = {text: '', comments: []}
const unasked = new Map<string, Unasked>(), listeners = new Set<() => void>()
const kept = (conversation: string) => 'theora.side.' + conversation
const subscribe = (listener: () => void) => { listeners.add(listener); return () => { listeners.delete(listener) } }
function read(conversation: string) {
  if (!unasked.has(conversation)) unasked.set(conversation, JSON.parse(sessionStorage.getItem(kept(conversation)) ?? 'null') ?? nothing)
  return unasked.get(conversation)!
}
function write(conversation: string, change?: Partial<Unasked>) {
  const next = change ? {...read(conversation), ...change} : nothing
  unasked.set(conversation, next)
  if (next.text || next.comments.length) sessionStorage.setItem(kept(conversation), JSON.stringify(next))
  else sessionStorage.removeItem(kept(conversation))
  listeners.forEach(listener => listener())
}
/** Puts words in the question that is not asked yet. */
export const askAbout = (conversation: string, quote: string) => write(conversation, {comments: [...read(conversation).comments, {path: '', line: 0, range: '', quote, text: ''}]})

/** Why nothing can be asked on the side of a conversation: none of its models can be held to reading. */
export function noQuestion(models: ChatModels, view?: View) {
  const all = models?.data?.models
  return view && all && !chatModels(all, view.model, [], () => {}, true).held ? looseModel(all, view.model) || say('읽기만 하게 막을 수 있는 모델이 없습니다') : ''
}

const touch = () => matchMedia('(pointer: coarse)').matches

/** Where the person writes, with the model that answers. */
function Box({text, comments, change, ask, stop, model, pick, chosen, note, around, models, busy, error}: {
  text: string; comments: PanelComment[]; change: (words: {text?: string; comments?: PanelComment[]}) => void
  ask: () => void; /** Set while it answers: nothing goes meanwhile. */ stop?: () => void
  /** The model shown, and the one the list starts from. */
  model?: Target; chosen?: Target; pick: (model: Target) => void; note?: string; around: Around; models: ChatModels; busy: boolean; error?: string
}) {
  const [open, setOpen] = useState(false), field = useRef<HTMLTextAreaElement>(null)
  const {send} = usePreferences()
  const limits = useMemo(() => companyLimits(around.accounts), [around.accounts])
  const {groups, recent} = chatModels(models?.data?.models ?? [], model ?? chosen, around.conversations, chosen => { setOpen(false); pick(chosen); if (!touch()) field.current?.focus() }, true)
  // The panel gives its focus to what comes into it. This one came in the place of the box where the question was typed.
  useEffect(() => { if (!touch() && (!document.activeElement || document.activeElement === document.body)) field.current!.focus({preventScroll: true}) }, [])
  function type(e: KeyboardEvent) {
    if (e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229) return
    if (e.key === 'Escape') { e.preventDefault(); stop?.() }
    else if (e.key === 'Enter' && !e.altKey && !touch() && (send === 'enter' ? !e.shiftKey : e.ctrlKey || e.metaKey)) { e.preventDefault(); if (!stop) ask() }
  }
  const name = model ? modelLabel(model.model, model.provider) : say('모델 고르기')
  return <div className="side-box">
    {comments.length > 0 && <div className="cchips">{comments.map((c, i) => <span className="cchip" key={i}><span className="go" title={firstWords(commentWords(c))}><Icon name="quote"/><b>{commentLine(c)}</b><span>· {oneLine(c.text || c.quote)}</span></span>
      <IconButton name="close" label={say('댓글 빼기')} disabled={busy} onClick={() => change({comments: comments.filter(other => other !== c)})}/></span>)}</div>}
    <DraftArea ref={field} rows={1} value={text} readOnly={busy} aria-label={say('곁질문')} placeholder={say('하던 일은 그대로 두고 따로 묻기')} onChange={e => change({text: e.target.value})} onKeyDown={type}/>
    <div className="row"><Pick label={say('곁질문의 모델')} value={name} title={say('모델 고르기')} className="models" disabled={busy} open={open} setOpen={setOpen}><ModelList groups={groups} recent={recent} limits={limits}/></Pick>
      {note && <span className="dim" title={note}>{note}</span>}<span className="gap"/>
      {stop ? <IconButton name="stop" label={say('응답 멈춤')} onClick={stop}/>
        : <IconButton name="send" className="send" label={say('보내기')} disabled={busy || !model || !text.trim() && !comments.length} onClick={ask}/>}</div>
    {error && <div role="alert" className="input-error">{error}</div>}
  </div>
}

interface Asking { home: View; around: Around; models: ChatModels }

const firsts = [say('지금까지 한 일을 짧게 알려 줘'), say('내가 놓친 것이 있을까?'), say('지금 하는 일은 어디까지 왔어?')]

/** A question that is not asked yet. The conversation is read when it is. */
function Unsent({home, around, models}: Asking) {
  const {text, comments, model: chosen} = useSyncExternalStore(subscribe, () => read(home.id))
  const [busy, setBusy] = useState(false), [error, setError] = useState('')
  const model = chosen ?? chatModels(models?.data?.models ?? [], home.model, around.conversations, () => {}, true).held
  async function ask(text: string) {
    if (busy || !model || !text.trim() && !comments.length) return
    setBusy(true); setError('')
    try {
      const {id} = await request<{id: string}>(conversationEndpoint(home.id) + '/side', {text, comments, model})
      write(home.id)
      settle(swapItem(readPage().layout!, panelPath(home.id, 'side'), panelPath(home.id, 'side', {chat: id})))
    } catch (e) { setError(errorText(e)); setBusy(false) }
  }
  const other = model && (model.provider !== home.model.provider || model.model !== home.model.model)
  return <div className="side-question"><div className="side-words">{!text.trim() && <div className="side-firsts">{firsts.map(words =>
      <button type="button" key={words} disabled={busy || !model} onClick={() => void ask(words)}>{words}</button>)}</div>}</div>
    <Box text={text} comments={comments} change={words => write(home.id, words)} ask={() => void ask(text)} model={model} chosen={home.model} pick={model => write(home.id, {model})}
      note={other ? say('앞부분을 처음부터 다시 읽습니다') : ''} around={around} models={models} busy={busy} error={error || models?.error}/></div>
}

/** What stands under an answer. */
function Foot({text, spent, join, grow}: {text: string; spent: Spent; join: () => void; grow?: () => void}) {
  return <div className="side-foot"><SpentLine spent={spent} model/><CopyButton text={text} label={say('답변 복사')}/>
    <button type="button" className="btn" onClick={join}>{say('입력창에 붙이기')}</button><button type="button" className="btn" disabled={!grow} onClick={grow}>{say('대화로 키우기')}</button></div>
}

/** Only this box needs to see the draft change while the person writes. */
function FollowUp({draft, view, around, models, error, ask, stop, pick}: Omit<Asking, 'home'> & {
  draft: Draft; view: View; error: string; ask: () => void; stop?: () => void; pick: (model: Target) => void
}) {
  const {words, error: unsaved, sending} = useDraft(draft, view.rewind)
  return <Box text={words.text} comments={words.comments} change={words => draft.change(words)} ask={ask} stop={stop}
    model={view.model} pick={pick} around={around} models={models} busy={sending} error={error || unsaved}/>
}

/** A question that was asked, with its answers and what was asked after them. */
function Asked({home, id, around, models, add}: Asking & {id: string; add: (c: PanelComment) => void}) {
  const {view, error: unread, live, refresh} = useChat(id), draft = draftOf(id), {go} = useContext(Leads)
  const [error, setError] = useState(''), [older, setOlder] = useState<Item[]>([]), [folded, setFolded] = useState('')
  const list = useRef<HTMLDivElement>(null), atEnd = useRef(true)
  const follow = useCallback(() => { if (atEnd.current && list.current) list.current.scrollTop = list.current.scrollHeight }, [])
  useLayoutEffect(follow, [view, follow])
  const last = useRef(view)
  useLayoutEffect(() => {
    const was = last.current?.items ?? [], back = last.current?.rewind !== view?.rewind, first = view?.items[0]?.id ?? 0
    last.current = view
    // What the page no longer holds stays in sight, unless it is gone or some of it was never read.
    const shifted = was.filter(it => it.id < first)
    if (back || shifted.length && shifted.length === was.length) setOlder([])
    else if (shifted.length) setOlder(older => [...older, ...shifted])
  }, [view])
  if (!view) return unread ? <div className="side-question"><div className="side-words dim">{home.sides.some(side => side.id === id) ? unread : say('지운 곁질문입니다')}</div></div> : <Loading/>
  const at = conversationEndpoint(id), first = view.items[0]?.id ?? 0, {pending} = view
  const items = [...older.filter(it => it.id < first), ...view.items], own = items.filter(it => it.recorded_at > view.created_at)
  const working = view.status === 'working' || view.status === 'asking' || view.status === 'preparing'
  const attempt = (work: () => Promise<unknown>) => { setError(''); work().then(refresh, e => setError(errorText(e))) }
  const ask = () => {
    if (draft.read().sending || !hasWords(draft.read().words)) return
    atEnd.current = true
    attempt(() => draft.send(({text, comments}) => request(at + '/messages', {text, files: [], ...comments.length ? {comments} : {}, later: false})))
  }
  const grow = working ? undefined : () => void request(at + '/grow', {}).then(() => go(conversationPath(id), true), toastFailure)
  let said: string[] = []
  const mine = (it: Item, key: string) => <div className="msg me" key={key}><div><Markdown text={it.text ?? ''}/></div></div>
  const rows = own.flatMap((it): ReactNode[] => {
    const {spent} = it, foot = () => {
      const text = said.join('\n\n')
      return text ? [<Foot key={'foot' + it.id} text={text} spent={spent!} grow={grow} join={() => add({path: '', line: 0, range: '', quote: text, text: '', side: true})}/>] : []
    }
    if (it.kind === 'human') { said = []; return [mine(it, 'item' + it.id)] }
    if (it.kind === 'assistant') { said.push(it.text ?? ''); return [<div className="msg" key={it.id}><Markdown text={it.text ?? ''}/></div>] }
    if (it.kind === 'tools') return (it.calls ?? []).flatMap(c => c.visual ? [<div className="msg" key={c.id}><VisualFigure conversation={id} visual={{id: c.id, title: c.visual}} pick={text => draft.pick(c.visual!, c.id, text)}/></div>] : [])
    return spent ? [...spent.stopped ? [<div className="flow" key={it.id}><Icon name="stop"/><span>{say('사용자가 멈춤')}</span></div>] : [], ...foot()] : []
  })
  return <div className="side-question">
    <div className="side-head">{say('본 대화의 {time}까지 읽음', {time: timeOf(view.created_at)})}</div>
    <div className="side-words" ref={list} onScroll={({currentTarget: box}) => { atEnd.current = box.scrollHeight - box.clientHeight - box.scrollTop < 24 }}>
      {items[0] && own.length === items.length && <button type="button" className="btn" onClick={() => attempt(async () => {
        atEnd.current = false
        const page = await request<View>(at + '?before=' + items[0].id)
        setOlder([...page.items, ...items.filter(it => it.id < first)])
      })}>{say('앞의 말 보기')}</button>}
      {rows}{view.sent.map(it => mine(it, 'sent' + it.seq))}
      <ReplyTail live={live} view={view} working={working && !pending} follow={follow}/>
      {view.status === 'error' && <ChatError view={view} accounts={around.accounts} version={around.version} refresh={refresh}/>}</div>
    {/* The keys that answer a card belong to the message box of the conversation. */}
    {pending && <Under value={true}><Permission key={pending.id} p={pending} conversation={id} view={view} refresh={refresh} setCard={() => {}} openCard={() => {}} back={() => {}}
      folded={folded === pending.id} fold={() => setFolded(folded ? '' : pending.id)}/></Under>}
    <FollowUp draft={draft} view={view} ask={ask} stop={working ? () => attempt(() => request(at + '/interrupt', {})) : undefined}
      pick={model => attempt(() => request(at + '/model', model, undefined, 'PUT'))} around={around} models={models} error={error}/>
  </div>
}

/** A question on the side of a conversation, which goes on by itself meanwhile. */
export const SideQuestion = ({id, add, ...asking}: Asking & {id: string; add: (c: PanelComment) => void}) => id ? <Asked key={id} id={id} add={add} {...asking}/> : <Unsent {...asking}/>
