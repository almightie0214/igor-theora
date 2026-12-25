import { act } from './actions'
import type { Target } from './ChatModel'
import { conversationEndpoint, request, statusOf, type Task } from './api'
import type { ChangedFile } from './comparison'
import { ask, bringBack } from './discard'
import type { WordOutline } from './conversation'
import { draftOf } from './draft'
import type { Moves } from './GoingBack'
import { say } from './text'
import { toast } from './Toast'

/** What going back to the start of a turn changes, and what it leaves. */
export interface Look {
  /** The last word of the person's, so that the server knows what they saw. */
  last: number
  /** other: no tool of the model wrote it. */
  files: (ChangedFile & {other?: boolean})[]; git: Moves
  /** Why the files cannot go back. */
  stuck?: string
  /** Files that a tool wrote and no backup holds. */
  kept: Ran
  shell: Ran; mcp: Ran; tasks: Task[]; rules: string[]
  jobs: string[]; working: boolean
  /** Something is lost or stays, which the person is to see first. */
  ask: boolean
}
interface Ran { count: number; first: string[] }
export type What = 'both' | 'talk' | 'files'
/** Has the assistant answer the word again, with this model if it is given. */
export interface Again { model?: Target }
export interface Back { seq: number; /** How the word begins. */ words: string; what: What; look: Look; again?: Again }

export const lookBack = (conversation: string, seq: number) => request<Look>(conversationEndpoint(conversation) + '/rewind?seq=' + seq)
export const filesGo = ({files, git, stuck}: Look) => !stuck && (files.length > 0 || !!git.moved)

/** Goes back to the start of a turn. A window asks first when something is lost by that or stays. */
export async function askBack(conversation: string, {seq, summary: words}: Pick<WordOutline, 'seq' | 'summary'>, what: What = 'both', again?: Again) {
  const look = await lookBack(conversation, seq), back = {seq, words, look, again, what: filesGo(look) || what === 'files' ? what : 'talk' as const}
  if (what === 'files' && !filesGo(look) && !look.stuck) return toast(say('그 뒤로 바뀐 파일이 없습니다'))
  return look.ask ? ask({conversation, ...back}) : goBack(conversation, back)
}

export async function goBack(conversation: string, {seq, what, look, again}: Omit<Back, 'words'>) {
  // What was just typed goes aside with the rest.
  if (what !== 'files') await draftOf(conversation).settle()
  const {rewind, undo} = await request<{rewind?: number; undo?: number}>(conversationEndpoint(conversation) + '/rewind', {seq, what, last: look.last, again: !!again, model: again?.model}), n = look.files.length
  if (again) return
  // The words are in the message box now, for the person to go on with.
  if (rewind && !matchMedia('(pointer: coarse)').matches) requestAnimationFrame(() => act('box'))
  toast(what === 'files' ? say('파일을 되돌렸습니다') : undo && n ? say('되감고 파일 {n}개를 되돌렸습니다', {n}) : say('되감았습니다'),
    rewind ? () => undoBack(conversation, rewind, undo) : undo ? () => bringBack(conversation, {n: undo, turn: seq}) : undefined)
}

/** Takes going back back, with the files it put back unless the person leaves these. A window asks when they changed since. */
export async function undoBack(conversation: string, row: number, undo?: number, what?: What) {
  await draftOf(conversation).settle()
  try { await request(conversationEndpoint(conversation) + '/rewound/' + row + '/undo', {files: what !== 'talk', sure: what === 'both'}) } catch (e) {
    if (what || !undo || statusOf(e) !== 409) throw e
    return ask({conversation, undo: {n: undo}, row})
  }
  toast(say('되감기를 취소했습니다'))
}

/** Has the assistant go on without what was said until now, which stays on the screen. */
export async function startFresh(conversation: string) {
  const {event, stopped} = await request<{event: number; stopped: number}>(conversationEndpoint(conversation) + '/fresh', {})
  if (!matchMedia('(pointer: coarse)').matches) act('box')
  toast(stopped ? say('맥락을 새로 시작합니다 · 뒤에서 돌던 명령 {n}개를 끝냈습니다', {n: stopped}) : say('맥락을 새로 시작합니다'), () => undoFresh(conversation, event))
}
export async function undoFresh(conversation: string, row: number) {
  await request(conversationEndpoint(conversation) + '/rewound/' + row + '/undo', {})
  toast(say('앞의 대화를 알고 이어 갑니다'))
}
