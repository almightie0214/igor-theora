/** Continuous mono PCM with a bounded pre-roll. No recorder startup can cut the first syllable. */
export class VoicePCM {
  private ring: Float32Array
  private cursor = 0
  private filled = 0
  private chunks: Float32Array[] = []
  private pending = 0
  private next = 0
  recording = false
  constructor(private rate: number, private preview?: (pcm: ArrayBuffer) => void) { this.ring = new Float32Array(Math.ceil(rate * .4)) }
  feed(samples: Float32Array, detect: () => void) {
    detect()
    if (this.recording) {
      this.chunks.push(samples.slice())
      this.pending += samples.length
      if (this.preview && this.pending >= this.rate * .16) {
        const input = this.join(this.chunks.slice(this.next))
        const data = new ArrayBuffer(Math.floor(input.length * 16000 / this.rate) * 2)
        this.convert(input, new DataView(data))
        this.preview(data)
        this.next = this.chunks.length
        this.pending = 0
      }
    }
    for (const sample of samples) {
      this.ring[this.cursor] = sample
      this.cursor = (this.cursor + 1) % this.ring.length
      this.filled = Math.min(this.filled + 1, this.ring.length)
    }
  }
  start() {
    const before = new Float32Array(this.filled)
    for (let i = 0; i < before.length; i++) before[i] = this.ring[(this.cursor - this.filled + i + this.ring.length) % this.ring.length]
    this.chunks = [before]; this.pending = before.length; this.next = 0; this.recording = true
  }
  clear() {this.chunks = []; this.recording = false; this.cursor = 0; this.filled = 0}
  finish(deliver: boolean): Blob | undefined {
    const chunks = this.chunks
    this.clear()
    if (!deliver) return
    const input = this.join(chunks)
    const count = Math.floor(input.length * 16000 / this.rate), buffer = new ArrayBuffer(44 + count * 2), view = new DataView(buffer)
    const text = (at: number, value: string) => {for (let i = 0; i < value.length; i++) view.setUint8(at + i, value.charCodeAt(i))}
    text(0, 'RIFF'); view.setUint32(4, 36 + count * 2, true); text(8, 'WAVE'); text(12, 'fmt ')
    view.setUint32(16, 16, true); view.setUint16(20, 1, true); view.setUint16(22, 1, true)
    view.setUint32(24, 16000, true); view.setUint32(28, 32000, true); view.setUint16(32, 2, true); view.setUint16(34, 16, true)
    text(36, 'data'); view.setUint32(40, count * 2, true)
    this.convert(input, new DataView(buffer, 44))
    return new Blob([buffer], {type:'audio/wav'})
  }
  private join(chunks: Float32Array[]) {
    const input = new Float32Array(chunks.reduce((sum, chunk) => sum + chunk.length, 0))
    let offset = 0
    for (const chunk of chunks) {input.set(chunk, offset); offset += chunk.length}
    return input
  }
  private convert(input: Float32Array, view: DataView) {
    for (let i = 0; i < view.byteLength / 2; i++) {
      const first = Math.floor(i * this.rate / 16000), last = Math.max(first + 1, Math.floor((i + 1) * this.rate / 16000))
      let sum = 0
      for (let j = first; j < last; j++) sum += input[j] ?? 0
      const sample = Math.max(-1, Math.min(1, sum / (last - first)))
      view.setInt16(i * 2, Math.round(sample * (sample < 0 ? 32768 : 32767)), true)
    }
  }
}
