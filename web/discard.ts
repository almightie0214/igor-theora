import { useSyncExternalStore } from 'react'
import { conversationEndpoint, request, statusOf } from './api'
import type { Back } from './rewind'
import { say } from './text'
import { toast } from './Toast'

/** Something that was taken back: a file, a hunk of it, or without a path all files, before they went back to the start of a turn or came back themselves. */
export interface Undo { n: number; path?: string; /** Where the hunk was; without it, all of the file. */ line?: number; turn?: number }

const nameOf = (path: string) => path.split('/').pop()!

/** Whether a person can take back what a range shows. Commits and other branches hold still. */
export const canDiscard = (range: string) => range === 'work' || range === 'all' || range.startsWith('turn:')
export const discardWords = (range: string) => range === 'work'
  ? {name: say('버리기'), sure: say('한 번 더 누르면 버립니다')} : {name: say('되돌리기'), sure: say('한 번 더 누르면 되돌립니다')}

/** Takes back a hunk of a file as the screen shows it, by its place among them, or all that the range changed in the file. */
export async function discard(conversation: string, range: string, {path, sum}: {path: string; sum: string}, hunk?: number) {
  const {undo} = await request<{undo: number}>(conversationEndpoint(conversation) + '/discard', {range, path, sum, hunk})
  toast(range === 'work' ? say('버렸습니다 · {file}', {file: nameOf(path)}) : say('되돌렸습니다 · {file}', {file: nameOf(path)}), () => bringBack(conversation, {n: undo, path}))
}
/** Unless the person is sure, all files come back only when nothing changed since. Otherwise a window shows what would. */
export async function bringBack(conversation: string, undo: Undo, sure = false) {
  const {n, path} = undo
  try { await request(conversationEndpoint(conversation) + '/undo/' + n, {sure}) } catch (e) {
    if (path || sure || statusOf(e) !== 409) throw e
    return ask({conversation, undo})
  }
  toast(path ? say('되살렸습니다 · {file}', {file: nameOf(path)}) : say('파일을 되살렸습니다'))
}
export const undoName = ({path, line, turn}: Undo) => path ? nameOf(path) + (line ? ':' + line : '')
  : turn ? say('턴 {t} 전으로 되돌리기 전의 파일', {t: turn}) : say('되살리기 전의 파일')

/** What the person decides on in a window first: files that are to come back though they changed since, with the row of the
 * conversation that comes back with them, or a turn to go back to. */
export type Asked = {conversation: string} & ({undo: Undo; row?: number} | Back)
let asked: Asked | undefined
const listeners = new Set<() => void>()
export function ask(next?: Asked) {
  asked = next
  listeners.forEach(listener => listener())
}
const subscribe = (listener: () => void) => { listeners.add(listener); return () => { listeners.delete(listener) } }
export const useAsked = () => useSyncExternalStore(subscribe, () => asked)
