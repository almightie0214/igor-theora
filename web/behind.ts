/** What the pages in the background hear of: new states and sounds. A browser opens six connections to one console for all its
 * pages together, and this one never ends. So one page listens, and tells the others. */
export function listenBehind(hear: (type: string, data: string) => void) {
  const others = new BroadcastChannel('theora-behind'), left = new AbortController(), {locks} = navigator
  others.onmessage = ({data: {type, data}}) => hear(type, data)
  const listen = () => new Promise<void>(done => {
    if (left.signal.aborted) return done() // The page may have left before its turn came, and gets it all the same.
    const source = new EventSource('/api/events?only=attention')
    for (const kind of ['attention', 'sound']) source.addEventListener(kind, ({type, data}) => {
      hear(type, data)
      if (locks) others.postMessage({type, data})
    })
    left.signal.addEventListener('abort', () => { source.close(); done() })
  })
  // A browser has no locks on a page that came over plain HTTP from another computer. There each page listens for itself.
  if (locks) locks.request('theora-behind', {signal: left.signal}, listen).catch(() => {})
  else void listen()
  return () => { others.close(); left.abort() }
}
