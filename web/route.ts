import { conversationPath, startPath, taskPath } from './api'
import { say } from './text'

export const sections = {accounts:say('계정'), models:say('모델'), permissions:say('권한'), mcp:'MCP', skills:say('스킬/플러그인'), tokens:say('토큰 분석'), notify:say('알림'), general:say('일반')} as const
export type Section = keyof typeof sections
export const isSection = (s: string | null): s is Section => !!s && Object.hasOwn(sections,s)
/** A conversation view the panel shows instead of a Task. */
export type PanelView = 'agents' | 'changes' | 'todos' | 'file' | 'canvas' | 'visual' | 'terminal'

/** What lies over the screen, by the address of the page. */
export function readOver(path = location.pathname) {
  const section = /^\/settings\/([^/]+)\/?$/.exec(path)?.[1] ?? null
  return {now: path === '/now', settings: isSection(section) ? section : undefined}
}

/** Reads the address of a screen: a conversation, a new one, a Task or the archive, and what the panel shows beside it.
 * `side` is the address without what the panel shows, empty for none of these, and `path` the whole without the place in the conversation. */
export function readScreen(address: string) {
  const {pathname: path, search, hash} = new URL(address, location.origin)
  const match = /^(?:\/c\/([^/]+))?(?:\/task\/([^/]+)(?:\/(record|log|context|report|changes)|\/piece\/([^/]+)(?:\/(changes|context|report))?)?|\/panel\/(agents|changes|todos|file|canvas|visual|terminal))?\/?$/.exec(path)
  const decode = (s?: string) => decodeURIComponent(s || '')
  let conversation = '', id = '', piece = ''
  try { [conversation,id,piece] = [match?.[1],match?.[2],match?.[4]].map(decode) } catch { /* Invalid escape. */ }
  const query = new URLSearchParams(search)
  const view = (conversation && match?.[6] || '') as PanelView | ''
  const archive = path === '/archive', start = Number(/^\/new\/(\d+)$/.exec(path)?.[1]) || 0
  const side = !match && !archive && !start ? '' : conversation ? conversationPath(conversation) : id ? taskPath(id) : archive ? '/archive' : startPath(start)
  return {side, path: id || view ? path + search : side, archive, start, hash, conversation, id, piece, view,
    file: view ? query.get('path') || '' : '', frame: query.get('frame') || '', visual: Number(query.get('id')) || 0, shell: Number(query.get('shell')) || 0, job: Number(query.get('job')) || 0, line: Number(query.get('line')) || 0, to: Number(query.get('to')) || 0, old: query.get('old') === '1', turn: query.get('turn') || 'all',
    tab: match?.[3] || match?.[5] || (piece ? 'log' : 'progress'), session: query.get('session')}
}
/** What a side shows. The panel is undefined until the person opened or closed it, and shut while it belongs to another side. */
export type Route = ReturnType<typeof readScreen> & {panel?: boolean; card?: string}
