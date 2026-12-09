export function readRoute(path = location.pathname, search = location.search, state = history.state) {
  const match = /^(?:\/c\/([^/]+))?(?:\/task\/([^/]+)(?:\/(record|log|context|report|changes)|\/piece\/([^/]+)(?:\/(changes|context|report))?)?)?\/?$/.exec(path)
  const decode = (s?: string) => decodeURIComponent(s || '')
  let conversation = '', id = '', piece = ''
  try { [conversation,id,piece] = [match?.[1],match?.[2],match?.[4]].map(decode) } catch { /* Invalid escape. */ }
  return {conversation, id, piece, archives: /^\/settings\/archives\/?$/.test(path), permissions: /^\/settings\/permissions\/?$/.test(path),
    models: /^\/settings\/models\/?$/.test(path), usage: /^\/usage\/?$/.test(path),
    inbox: path === '/inbox' || path === '/inbox/', tab: match?.[3] || match?.[5] || (piece ? 'log' : 'progress'),
    session: new URLSearchParams(search).get('session'), panel: state?.panel as boolean | undefined, todos: Boolean(state?.todos)}
}
