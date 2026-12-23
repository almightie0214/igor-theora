import { useState } from 'react'
import { type Task } from './api'
import type { Conversation } from './conversation'
import { say } from './text'

/** What a conversation or a Task shows, as the server worked it out. The screens only read it. */
export interface Attention {
  state: 'wait' | 'work' | 'seen'
  kind?: 'permission' | 'question' | 'answer' | 'error' | 'task' | 'work'
  since?: string; line?: string
  /** The open question or permission: only an answer settles it. */
  ask?: string
}
export type Attentions = Record<string, Attention>
export const states: Record<Attention['state'], string> = {wait: say('확인 필요'), work: say('작업 중'), seen: say('확인함')}

/** What it shows now: the last the stream told, or else what the list came with. */
export const shows = (live: Attentions, of: {id: string; attention?: Attention}): Attention => live[of.id] ?? of.attention ?? {state: 'seen'}

/** What the lists show one of: a conversation with its Tasks, a Task no conversation reports, or an error of the app. */
export interface Item { id: string; title: string; repo: string; at: Attention; chat?: Conversation; kids: Task[]; task?: Task }

const taskNumber = (t: Task) => Number(t.id.slice(2))

/** What is live, latest first. A Task stays with the conversation it was registered from, whatever its project. */
export function listItems(conversations: Conversation[], tasks: Task[], errors: {id: number; text: string; recorded_at: string}[], live: Attentions): Item[] {
  const chats = conversations.filter(c => !c.archived).map((c): Item => ({id: c.id, title: c.title || c.id, repo: c.repo, chat: c, at: shows(live, c),
    kids: tasks.filter(t => t.origin_conversation === c.id || t.id === c.task).sort((a, b) => taskNumber(a) - taskNumber(b))}))
  const held = new Set(chats.flatMap(c => c.kids.map(t => t.id)))
  return [...chats,
    ...tasks.filter(t => !t.archived && !held.has(t.id)).map((t): Item => ({id: t.id, title: t.title, repo: t.repo, task: t, kids: [], at: shows(live, t)})),
    ...errors.map((e): Item => ({id: 'app-' + e.id, title: say('앱 오류'), repo: '', kids: [], at: {state: 'wait', kind: 'error', since: e.recorded_at, line: e.text}}))]
}

const rank = ({ask, state}: Attention) => ask ? 0 : {wait: 1, work: 2, seen: 3}[state]
const since = (a: Attention) => a.since ?? ''
/** Questions first, then the rest that waits, what works and what is seen; the latest of each first. */
export const byState = (a: Attention, b: Attention) => rank(a) - rank(b) || since(b).localeCompare(since(a))
/** Where the person goes next: questions first, then the rest, the longest wait first. An error of the app has no screen to go to. */
export const queueOf = (items: Item[]) => items.filter(i => i.at.state === 'wait' && (i.chat || i.task))
  .sort((a, b) => Number(!!b.at.ask) - Number(!!a.at.ask) || since(a.at).localeCompare(since(b.at)))

/** A dot that something is at work. All of them blink together. */
export function Busy({label}: {label?: string}) {
  const [delay] = useState(() => `-${Date.now() % 1200}ms`)
  return <i className="dot run pulse" style={{animationDelay: delay}} role={label && 'img'} aria-label={label}/>
}

export const Dot = ({at}: {at: Attention}) => at.state === 'seen' ? null : at.kind === 'error' ? <i className="bang" role="img" aria-label={say('오류')}>!</i>
  : at.state === 'work' ? <Busy label={states.work}/> : <i className="dot wait" role="img" aria-label={states.wait}/>

/** The state beside a title, in words. */
export const Standing = ({at}: {at?: Attention}) => at && at.state !== 'seen' ? <span className="standing"><Dot at={at}/><span>{at.kind === 'error' ? say('오류') : states[at.state]}</span></span> : null
