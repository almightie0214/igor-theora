export const sections = {accounts:'계정', models:'모델', permissions:'권한', mcp:'MCP', archives:'보관 정리', usage:'사용량', look:'화면'} as const
export type Section = keyof typeof sections
export const isSection = (s: string | null): s is Section => !!s && Object.hasOwn(sections,s)
/** A conversation view the panel shows instead of a Task. */
export type PanelView = 'agents' | 'changes' | 'todos' | 'file' | 'canvas' | 'visual' | 'terminal'

export function readRoute(path = location.pathname, search = location.search, state = history.state) {
  const match = /^(?:\/c\/([^/]+))?(?:\/task\/([^/]+)(?:\/(record|log|context|report|changes)|\/piece\/([^/]+)(?:\/(changes|context|report))?)?|\/panel\/(agents|changes|todos|file|canvas|visual|terminal))?\/?$/.exec(path)
  const decode = (s?: string) => decodeURIComponent(s || '')
  let conversation = '', id = '', piece = ''
  try { [conversation,id,piece] = [match?.[1],match?.[2],match?.[4]].map(decode) } catch { /* Invalid escape. */ }
  const section = /^\/settings\/([^/]+)\/?$/.exec(path)?.[1] || ''
  const query = new URLSearchParams(search)
  const view = (conversation && match?.[6] || '') as PanelView | ''
  return {conversation, id, piece, settings: isSection(section) ? section : undefined, view,
    file: view ? query.get('path') || '' : '', frame: query.get('frame') || '', visual: Number(query.get('id')) || 0, shell: Number(query.get('shell')) || 0, job: Number(query.get('job')) || 0, line: Number(query.get('line')) || 0, old: query.get('old') === '1', turn: query.get('turn') || 'all',
    inbox: path === '/inbox' || path === '/inbox/', tab: match?.[3] || match?.[5] || (piece ? 'log' : 'progress'),
    session: query.get('session'), panel: state?.panel as boolean | undefined, card: state?.card as string | undefined}
}
export type Route = ReturnType<typeof readRoute>
