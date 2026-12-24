import { conversationEndpoint, request } from './api'
import { say } from './text'
import { toast } from './Toast'

/** GET /api/conversations/{id}/undo, the last first. */
export interface Undo { n: number; at: string; path: string; /** Where the hunk was; without it, all of the file. */ line?: number }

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
export async function bringBack(conversation: string, {n, path}: {n: number; path: string}) {
  await request(conversationEndpoint(conversation) + '/undo/' + n, {})
  toast(say('되살렸습니다 · {file}', {file: nameOf(path)}))
}
export const undoName = ({path, line}: Undo) => nameOf(path) + (line ? ':' + line : '')
