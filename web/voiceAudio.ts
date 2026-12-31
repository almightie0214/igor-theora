import { errorText } from './api'
import { consoleFetch } from './login'
import { VoicePCM } from './voicePCM'
import { say } from './text'

let current: VoiceCapture | undefined

/** One microphone owner across dictation and the global voice screen. */
export class VoiceCapture {
  private pcm?: VoicePCM
  private processor?: ScriptProcessorNode
  private gain?: GainNode
  private stream?: MediaStream
  private context?: AudioContext
  private recorder?: MediaRecorder
  private timer?: ReturnType<typeof setInterval>
  private limit?: ReturnType<typeof setTimeout>
  private chunks: Blob[] = []
  private bytes = 0
  private deliver = false
  private closed = false
  private held = false
  private lastSpeech = 0
  private voiced = 0
  private noiseFloor = .005
  private onset = 0
  private quietFrames = 0
  private started = 0
  private peak = 0
  private confirmed = false
  private automatic = false
  constructor(private audio: (blob: Blob) => void, private failed: (error: string) => void, private listening: (recording: boolean) => void) {}

  async open(silence?: number) {
    current?.close()
    current = this
    if (!navigator.mediaDevices?.getUserMedia) throw new Error(say('이 브라우저에서는 마이크를 사용할 수 없습니다. HTTPS 또는 이 PC의 주소로 접속하세요.'))
    const stream = await navigator.mediaDevices.getUserMedia({audio: {echoCancellation: true, noiseSuppression: true}, video: false})
    if (this.closed) { stream.getTracks().forEach(t => t.stop()); return }
    this.stream = stream
    stream.getAudioTracks().forEach(track => track.addEventListener('ended', () => {
      if (!this.closed) { this.close(); this.failed(say('마이크 연결이 끊겼습니다. 다시 시작하세요.')) }
    }))
    this.automatic = silence !== undefined
    if (typeof AudioContext === 'undefined') { this.record(); return }
    this.context = new AudioContext()
    await this.context.resume()
    if (this.closed) return
    const source = this.context.createMediaStreamSource(stream)
    if (this.openPCM(source, silence)) {if (silence === undefined) this.record(); return}
    if (silence === undefined) {this.record(); return}
    const analyser = this.context.createAnalyser()
    analyser.fftSize = 2048
    source.connect(analyser)
    const samples = new Float32Array(analyser.fftSize)
    this.timer = setInterval(() => {
      if (this.held || this.closed) return
      analyser.getFloatTimeDomainData(samples)
      this.detect(samples, 50, silence)
    }, 50)
  }

  private recording() {return !!this.recorder || !!this.pcm?.recording}
  private openPCM(source: MediaStreamAudioSourceNode, silence?: number) {
    const context = this.context!
    if (typeof context.createScriptProcessor !== 'function') return false
    try {
      const processor = context.createScriptProcessor(2048, 1, 1), gain = context.createGain()
      this.processor = processor; this.gain = gain; gain.gain.value = 0
      this.pcm = new VoicePCM(context.sampleRate)
      processor.onaudioprocess = event => {
        if (this.held || this.closed) return
        const samples = event.inputBuffer.getChannelData(0)
        this.pcm?.feed(samples, () => {if (silence !== undefined) this.detect(samples, samples.length / context.sampleRate * 1000, silence)})
      }
      source.connect(processor); processor.connect(gain); gain.connect(context.destination)
      return true
    } catch {
      this.processor?.disconnect(); this.gain?.disconnect(); this.processor = undefined; this.gain = undefined; this.pcm = undefined
      return false
    }
  }
  private detect(samples: Float32Array, duration: number, silence: number) {
    const rms = Math.sqrt(samples.reduce((sum, x) => sum + x*x, 0) / samples.length), now = this.context?.currentTime ? this.context.currentTime * 1000 : performance.now()
    if (!this.recording() && this.quietFrames < 5 && rms < .06) {
      this.quietFrames++
      this.noiseFloor = Math.max(.005, this.noiseFloor + (rms - this.noiseFloor) / this.quietFrames)
    }
    const threshold = Math.max(.03, this.noiseFloor * 2.6)
    if (!this.recording()) {
      if (rms <= threshold) {this.noiseFloor = Math.max(.005, Math.min(.1, this.noiseFloor * .9 + rms * .1)); return}
      // Record provisionally to retain the wake word's first syllable; clicks are never delivered.
      this.record(); this.onset = 0; this.confirmed = false; this.started = now
    }
    if (rms > threshold) {
      this.onset += duration
      if (this.onset >= 150) this.confirmed = true
      this.lastSpeech = now; this.voiced += duration; this.peak = Math.max(this.peak, rms / threshold)
    } else this.onset = 0
    if (this.recording() && now - this.lastSpeech >= silence) this.stop(this.speech())
  }

  private speech() {
    return this.confirmed && this.voiced >= 300 && (this.voiced / Math.max(1, this.lastSpeech - this.started) >= .3 || this.peak >= 2)
  }

  private record() {
    if (!this.stream || this.recording() || this.closed || this.held) return
    if (this.pcm) {
      this.voiced = 0; this.peak = 0
      this.pcm.start()
      this.limit = setTimeout(() => this.stop(!this.automatic || this.speech()), 60000)
      this.listening(true)
      return
    }
    if (typeof MediaRecorder === 'undefined') {this.failed(say('녹음하지 못했습니다. 마이크 권한을 확인하세요.')); return}
    const mimeType = ['audio/webm;codecs=opus', 'audio/mp4', 'audio/ogg;codecs=opus'].find(type => MediaRecorder.isTypeSupported(type))
    try {
      const recorder = new MediaRecorder(this.stream, mimeType ? {mimeType} : undefined)
      this.recorder = recorder
      this.chunks = []; this.bytes = 0; this.voiced = 0; this.peak = 0; this.deliver = true
      this.lastSpeech = performance.now()
      recorder.ondataavailable = event => {
        this.bytes += event.data.size
        if (this.bytes > 25 * 1024 * 1024) { this.stop(false); this.failed(say('녹음이 너무 깁니다. 짧게 나누어 말해 주세요.')); return }
        if (event.data.size) this.chunks.push(event.data)
      }
      recorder.onerror = () => { this.close(); this.failed(say('녹음하지 못했습니다. 마이크 권한을 확인하세요.')) }
      recorder.onstop = () => {
        const blob = new Blob(this.chunks, {type: recorder.mimeType || mimeType || 'audio/webm'})
        this.chunks = []; this.recorder = undefined
        this.listening(false)
        if (this.deliver && !this.closed && blob.size) this.audio(blob)
      }
      recorder.start(250)
      this.limit = setTimeout(() => this.stop(!this.automatic || this.speech()), 60000)
      this.listening(true)
    } catch (e) { this.close(); this.failed(errorText(e)) }
  }

  stop(deliver = true) {
    clearTimeout(this.limit)
    this.deliver = deliver
    if (this.pcm?.recording) {
      const blob = this.pcm.finish(deliver && !this.closed)
      this.listening(false)
      if (blob?.size) this.audio(blob)
    }
    if (this.recorder?.state === 'recording') this.recorder.stop()
  }

  hold(value: boolean) {
    this.held = value
    this.onset = 0
    if (value) {this.stop(false); this.pcm?.clear()}
    this.stream?.getAudioTracks().forEach(track => { track.enabled = !value })
    if (!value) void this.context?.resume().catch(e => this.failed(errorText(e)))
  }

  close() {
    this.closed = true
    clearInterval(this.timer)
    this.stop(false)
    if (this.processor) this.processor.onaudioprocess = null
    this.processor?.disconnect(); this.gain?.disconnect(); this.pcm?.clear()
    this.stream?.getTracks().forEach(t => t.stop())
    void this.context?.close().catch(e => this.failed(errorText(e)))
    if (current === this) current = undefined
  }
}

export async function transcribe(blob: Blob, signal?: AbortSignal) {
  const body = new FormData(), extension = blob.type.includes('wav') ? 'wav' : blob.type.includes('mp4') ? 'mp4' : blob.type.includes('ogg') ? 'ogg' : 'webm'
  body.append('audio', new File([blob], 'voice.' + extension, {type: blob.type}))
  const response = await consoleFetch('/api/voice/transcribe', {method: 'POST', body, signal})
  const data = await response.json()
  if (!response.ok) throw new Error(data.error || say('음성 변환에 실패했습니다'))
  return String(data.text ?? '').trim()
}
