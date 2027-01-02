import { conversationPath, startPath, taskPath } from './api'
import { say } from './text'

/** The sections of the settings by what changes with them: what the person sees and hears, what models do, and this PC with what it keeps.
 * There are ten at most: a new setting finds its line, its group or a page inside one of these. */
export const sections = {screen:say('화면과 대화'), alerts:say('알림과 음성'), accounts:say('계정'), models:say('모델'), permissions:say('권한'), memory:say('기억과 지침'), tools:say('MCP와 스킬'), app:say('앱과 상태'), storage:say('저장과 정리'), tokens:say('토큰 분석')} as const
export type Section = keyof typeof sections
export const isSection = (s: string | null): s is Section => !!s && Object.hasOwn(sections,s)
/** A conversation view the panel shows instead of a Task. */
export type PanelView = 'agents' | 'changes' | 'todos' | 'file' | 'canvas' | 'visual' | 'terminal' | 'plan' | 'side' | 'time' | 'pr' | 'github' | 'web'

/** What lies over the screen, by the address of the page. */
export function readOver(path = location.pathname) {
  const page = path.split('#')[0], [, section = null, inner = ''] = /^\/settings\/([^/]+)(?:\/([^/]+))?\/?$/.exec(page) ?? [], schedules = page === '/now/schedules'
  return {now: page === '/now' || schedules, /** The overview shows what runs by itself. */ schedules,
    /** The list is for a phone, where the sections are a screen of their own. */ settings: isSection(section) ? section : page === '/settings' ? 'list' as const : undefined,
    /** The page inside the section, by the line that opens it. */ inner}
}

/** Reads the address of a screen: a conversation, a new one, a Task or the archive, and what the panel shows beside it.
 * `side` is the address without what the panel shows, empty for none of these, and `path` the whole without the place in the conversation. */
export function readScreen(address: string) {
  const {pathname: path, search, hash} = new URL(address, location.origin)
  const match = /^(?:\/c\/([^/]+))?(?:\/task\/([^/]+)(?:\/(record|log|context|report|changes)|\/piece\/([^/]+)(?:\/(changes|context|report))?)?|\/panel\/(agents|changes|todos|file|canvas|visual|terminal|plan|side|time|pr|github|web))?\/?$/.exec(path)
  const decode = (s?: string) => decodeURIComponent(s || '')
  let conversation = '', id = '', piece = ''
  try { [conversation,id,piece] = [match?.[1],match?.[2],match?.[4]].map(decode) } catch { /* Invalid escape. */ }
  const query = new URLSearchParams(search), item = Number(query.get('id')) || 0
  const view = (conversation && match?.[6] || '') as PanelView | ''
  const archive = path === '/archive', start = Number(/^\/new\/(\d+)$/.exec(path)?.[1]) || 0, compare = /^\/compare\/(C-\d+)$/.exec(path)?.[1] ?? ''
  const side = !match && !archive && !start && !compare ? '' : conversation ? conversationPath(conversation) : id ? taskPath(id) : archive ? '/archive' : compare ? path : startPath(start)
  return {side, path: id || view ? path + search : side, archive, compare, start, hash, conversation, id, piece, view,
    file: view ? query.get('path') || '' : '', frame: query.get('frame') || '', /** The call that put on the canvas what is to be seen there. */ put: Number(query.get('put')) || 0, visual: view === 'visual' ? item : 0, plan: view === 'plan' ? item : 0, name: query.get('name') || '', page: query.get('page') || '', own: query.get('own') || '', url: query.get('url') || '', shell: Number(query.get('shell')) || 0, job: Number(query.get('job')) || 0, run: query.get('run') || '', chat: view === 'side' ? query.get('chat') || '' : '', line: Number(query.get('line')) || 0, to: Number(query.get('to')) || 0, old: query.get('old') === '1', range: query.get('range') || 'all',
    tab: match?.[3] || match?.[5] || (piece ? 'talk' : 'progress'), session: query.get('session'), /** What was said in a Task: all of it when empty, or between the orchestrator and one part. */ said: query.get('said')}
}
export type Screen = ReturnType<typeof readScreen>

const shared = ['agents', 'changes', 'todos', 'canvas', 'time', 'pr', 'github']
/** Whether something in the panel is a view of the whole conversation, which shows the same of another one, and not one thing of it. */
export const isShared = (item: string) => shared.includes(item.split('?')[0])
/** The side that such a view stands beside alone, if it does not go from one to another: the canvas as the assistant put something there, for
 * most other conversations have none. */
export function onlyBeside(item: string) {
  const asked = new URLSearchParams(item.split('?')[1])
  return asked.has('put') ? conversationPath(asked.get('of')!) : ''
}
/** What an address opens in the panel, as the panel keeps it: a view of the conversation without its address, where `of` names the one
 * that the rest of it is meant of, and anything else with it. Empty when it opens nothing: a terminal is one shell or one command. */
export function itemOf(address: string) {
  const {conversation, id, view, path, shell, job} = readScreen(address)
  if (!isShared(view)) return id || shell || job || view && view !== 'terminal' ? path : ''
  const asked = new URLSearchParams(path.split('?')[1])
  if (asked.size) asked.set('of', conversation)
  return view + (asked.size ? '?' + asked : '')
}
/** The address of something in the panel beside a side. */
export function addressFor(item: string, side: string) {
  if (!isShared(item)) return item
  const [view, search] = item.split('?'), asked = new URLSearchParams(search), of = asked.get('of')
  asked.delete('of')
  return side + '/panel/' + view + (asked.size && (!of || conversationPath(of) === side) ? '?' + asked : '')
}
/** Names what something in the panel is, whatever place in it is asked for, or whichever plan of a conversation. */
export function keyOf(item: string) {
  if (!item || isShared(item)) return item.split('?')[0]
  const {side, id, view, file, visual, shell, job, run, chat, page, own} = readScreen(item)
  return JSON.stringify([side, id, view, file, visual, shell, job, run, chat, page, own])
}
