import { readPreference } from './layout'
import { say } from './text'

export const sections = {accounts:say('계정'), models:say('모델'), permissions:say('권한'), mcp:'MCP', skills:say('스킬/플러그인'), tokens:say('토큰 분석'), notify:say('알림'), general:say('일반')} as const
export type Section = keyof typeof sections
export const isSection = (s: string | null): s is Section => !!s && Object.hasOwn(sections,s)
/** A conversation view the panel shows instead of a Task. */
export type PanelView = 'agents' | 'changes' | 'todos' | 'file' | 'canvas' | 'visual' | 'terminal'

/** The screen settings open over: the last one shown, saved by the console as it shows it. */
export const screenKey = 'theora.screen'

/** The screen the overview lies over: its address and the state it was opened with. */
const underKey = 'theora.under'
interface Place { path: string; state: {panel?: boolean; card?: string} }
export const keepUnder = (place: Place) => sessionStorage.setItem(underKey, JSON.stringify(place))
export const readUnder = (): Place => JSON.parse(sessionStorage.getItem(underKey) || '{"path":"/","state":{}}')

/** Reads the address. `screen` is the address of the screen it shows, empty for settings and unknown addresses. */
export function readRoute(path = location.pathname, search = location.search, hash = location.hash, state = history.state): ScreenRoute & {settings?: Section} {
  const section = /^\/settings\/([^/]+)\/?$/.exec(path)?.[1]
  if (section !== undefined) {
    const screen = new URL(readPreference(screenKey) || '/', location.origin)
    return {...readPlace(screen, {}), screen: '', settings: isSection(section) ? section : undefined}
  }
  return readPlace(new URL(path + search + hash, location.origin), state)
}

function readPlace(url: URL, state: Place['state'] | null) {
  if (url.pathname !== '/now') return {...readScreen(url, state), now: false}
  const under = readUnder()
  return {...readScreen(new URL(under.path, location.origin), under.state), screen: '/now', now: true}
}

function readScreen({pathname: path, search, hash}: URL, state: Place['state'] | null) {
  const match = /^(?:\/c\/([^/]+))?(?:\/task\/([^/]+)(?:\/(record|log|context|report|changes)|\/piece\/([^/]+)(?:\/(changes|context|report))?)?|\/panel\/(agents|changes|todos|file|canvas|visual|terminal))?\/?$/.exec(path)
  const decode = (s?: string) => decodeURIComponent(s || '')
  let conversation = '', id = '', piece = ''
  try { [conversation,id,piece] = [match?.[1],match?.[2],match?.[4]].map(decode) } catch { /* Invalid escape. */ }
  const query = new URLSearchParams(search)
  const view = (conversation && match?.[6] || '') as PanelView | ''
  const archive = path === '/archive', start = Number(/^\/new\/(\d+)$/.exec(path)?.[1]) || 0
  return {screen: match || archive || start ? path + search : '', archive, start, hash, conversation, id, piece, view,
    file: view ? query.get('path') || '' : '', frame: query.get('frame') || '', visual: Number(query.get('id')) || 0, shell: Number(query.get('shell')) || 0, job: Number(query.get('job')) || 0, line: Number(query.get('line')) || 0, old: query.get('old') === '1', turn: query.get('turn') || 'all',
    tab: match?.[3] || match?.[5] || (piece ? 'log' : 'progress'),
    session: query.get('session'), panel: state?.panel as boolean | undefined, card: state?.card as string | undefined}
}
type ScreenRoute = ReturnType<typeof readPlace>
export type Route = ReturnType<typeof readRoute>
