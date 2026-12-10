export const sections = {accounts:'계정', models:'모델', permissions:'권한', archives:'보관 정리', usage:'사용량', look:'화면'} as const
export type Section = keyof typeof sections
export const isSection = (s: string | null): s is Section => !!s && Object.hasOwn(sections,s)

export function readRoute(path = location.pathname, search = location.search, state = history.state) {
  const match = /^(?:\/c\/([^/]+))?(?:\/task\/([^/]+)(?:\/(record|log|context|report|changes)|\/piece\/([^/]+)(?:\/(changes|context|report))?)?)?\/?$/.exec(path)
  const decode = (s?: string) => decodeURIComponent(s || '')
  let conversation = '', id = '', piece = ''
  try { [conversation,id,piece] = [match?.[1],match?.[2],match?.[4]].map(decode) } catch { /* Invalid escape. */ }
  const section = /^\/settings\/([^/]+)\/?$/.exec(path)?.[1] || ''
  return {conversation, id, piece, settings: isSection(section) ? section : undefined,
    inbox: path === '/inbox' || path === '/inbox/', tab: match?.[3] || match?.[5] || (piece ? 'log' : 'progress'),
    session: new URLSearchParams(search).get('session'), panel: state?.panel as boolean | undefined, todos: Boolean(state?.todos),
    card: state?.card as string | undefined}
}
