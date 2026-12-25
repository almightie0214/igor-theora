interface Watch {
  opened?: () => void
  /** What was printed. first: it starts with the output the console kept, in place of what came before. */
  data: (bytes: Uint8Array<ArrayBuffer>, first: boolean) => void
  /** What the console says of it, but for its end. */
  told?: (words: object) => void
  /** The command or the shell ended, and why. */
  end: (why: string) => void
  /** The connection dropped, with the reason if it gave one. */
  lost?: (why: string) => void
}

/** Follows a screen of the console over its WebSocket, connecting again when it drops until the screen ends. */
export function connectScreen(url: string, {opened, data, told, end, lost}: Watch) {
  let socket: WebSocket, stopped = false, ended = false, retry = 0, delay = 250
  const connect = () => {
    let first = true
    clearTimeout(retry)
    socket = new WebSocket(location.origin.replace(/^http/, 'ws') + url)
    socket.binaryType = 'arraybuffer'
    socket.onopen = () => { delay = 250; opened?.() }
    socket.onmessage = e => {
      if (typeof e.data === 'string') {
        const words = JSON.parse(e.data)
        ended = typeof words.end === 'string'
        return ended ? end(words.end) : told?.(words)
      }
      data(new Uint8Array(e.data), first)
      first = false
    }
    socket.onclose = e => {
      if (stopped || ended) return
      if (e.code === 1013) return connect() // fell behind the output: read the kept output again
      // A phone drops its connection while asleep. The command still runs until it ends: attach
      // again, waiting longer each time, and read the output the console kept.
      if (delay === 250) lost?.(e.reason ? ': ' + e.reason : e.code === 1006 ? '' : ' ' + e.code)
      retry = window.setTimeout(connect, delay)
      delay = Math.min(delay * 2, 10000)
    }
  }
  connect()
  const shown = () => { if (document.visibilityState === 'visible' && !stopped && !ended && socket.readyState === WebSocket.CLOSED) connect() }
  document.addEventListener('visibilitychange', shown)
  return {
    send: (words: string | Uint8Array<ArrayBuffer>) => { if (socket.readyState === WebSocket.OPEN) socket.send(words) },
    close: () => {
      stopped = true
      clearTimeout(retry)
      document.removeEventListener('visibilitychange', shown)
      socket.close()
    },
  }
}
