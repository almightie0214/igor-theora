import { say } from './text'
import { toast } from './Toast'

/** One socket per recording. Wait for each snapshot before sending more, so a
 * slow phone cannot leave a minute of previews ahead of the final transcript. */
export class VoicePreview {
  private socket?: WebSocket
  private pending: ArrayBuffer[] = []
  private bytes = 0
  private waiting = false
  constructor(private show: (text: string) => void) {
    try {
      const socket = this.socket = new WebSocket(location.origin.replace(/^http/, 'ws') + '/api/voice/preview')
      socket.onopen = () => this.flush()
      socket.onmessage = event => {
        if (!this.socket || typeof event.data !== 'string') return
        this.show(event.data)
        this.waiting = false
        this.flush()
      }
      socket.onclose = () => { if (this.socket) this.failed() }
    } catch { this.failed() }
  }
  feed(data: ArrayBuffer) {
    if (!this.socket) return
    this.pending.push(data)
    this.bytes += data.byteLength
    if (this.bytes > 64000) this.failed()
    else this.flush()
  }
  private flush() {
    if (!this.socket || this.socket.readyState !== WebSocket.OPEN || this.waiting || !this.bytes) return
    const block = new Uint8Array(this.bytes)
    let offset = 0
    for (const data of this.pending) { block.set(new Uint8Array(data),offset); offset += data.byteLength }
    this.pending = []; this.bytes = 0; this.waiting = true
    try { this.socket.send(block) } catch { this.failed() }
  }
  private failed() {
    this.close()
    toast(say('실시간 표시가 끊겼습니다. 녹음을 마치면 받아쓴 글이 표시됩니다.'))
  }
  close() {
    const socket = this.socket
    this.socket = undefined
    socket?.close()
    this.pending = []
    this.show('')
  }
}
