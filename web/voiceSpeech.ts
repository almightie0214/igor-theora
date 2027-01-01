import { errorText } from './api'
import { consoleFetch } from './login'
import { say } from './text'

/** What a device needs to hear this PC: one that is somewhere else gets half the sound, which is as clear as a call. */
const far = () => !['127.0.0.1', 'localhost', '[::1]'].includes(location.hostname)

interface How {
  /** This PC makes the voice. Without it the device reads with its own. */
  own?: boolean
  /** Another voice of this PC than the chosen one. */
  voice?: string
  /** Hears why this PC did not read, when the device goes on in its place. */
  instead?: (why: string) => void
}

/** Reads aloud a sentence at a time, so the first is heard while the next is made. A missing end cannot hold the microphone forever. */
export class VoiceSpeech {
  private serial = 0
  private timer?: ReturnType<typeof setTimeout>
  private done?: (failed?: string) => void
  private context?: AudioContext
  private source?: AudioBufferSourceNode
  private asked?: AbortController
  /** A browser lets sound out later only if it was begun in answer to a press. */
  unlock() {
    if (typeof AudioContext !== 'undefined') {
      this.context ??= new AudioContext()
      void this.context.resume().catch(() => {})
    }
    if (!window.speechSynthesis) return
    const utterance = new SpeechSynthesisUtterance(' ')
    utterance.volume = 0
    window.speechSynthesis.speak(utterance)
  }
  cancel() {
    this.serial++
    clearTimeout(this.timer)
    this.asked?.abort(); this.asked = undefined
    if (this.source) {this.source.onended = null; this.source.stop(); this.source = undefined}
    window.speechSynthesis?.cancel()
    this.done?.(); this.done = undefined
  }
  close() {
    this.cancel()
    void this.context?.close().catch(() => {}); this.context = undefined
  }
  /** Ends with what kept the browser from speaking, if anything did. */
  speak(text: string, language: string, {own, voice, instead}: How = {}): Promise<string | undefined> {
    this.cancel()
    const serial = this.serial, parts = sentences(text), asked = new AbortController()
    this.asked = asked
    const made: Promise<AudioBuffer | undefined>[] = []
    const make = (i: number) => {
      if (i < parts.length && !made[i]) {made[i] = this.sound(parts[i], voice, asked.signal); made[i].catch(() => {})}
      return made[i]
    }
    const read = async () => {
      let failure: string | undefined
      for (let i = 0; i < parts.length && serial === this.serial; i++) {
        let sound: AudioBuffer | undefined
        if (own) {
          try {sound = await make(i)}
          catch (e) {
            if (asked.signal.aborted) return
            own = false; instead?.(errorText(e))
          }
          if (serial !== this.serial) return
          if (own) void make(i + 1)
        }
        const failed = await (sound ? this.play(sound) : this.device(parts[i], language))
        if (failed === 'not-allowed' || failed === 'unsupported') return failed
        failure ??= failed // what one sentence failed by need not be true of the next
      }
      return failure
    }
    return new Promise(resolve => {
      this.done = resolve
      void read().then(failed => {if (serial === this.serial) {this.done = undefined; resolve(failed && reason(failed))}})
    })
  }
  /** The sound this PC makes of a sentence. None where its voice does not know the language. */
  private async sound(text: string, voice: string | undefined, signal: AbortSignal) {
    const response = await consoleFetch('/api/voice/speak', {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify({text, voice, half: far()}), signal})
    if (response.status === 204) return
    if (!response.ok) throw new Error((await response.json()).error)
    const data = await response.arrayBuffer()
    signal.throwIfAborted() // the context may be closed by now
    this.context ??= new AudioContext()
    return this.context.decodeAudioData(data)
  }
  private async play(sound: AudioBuffer) {
    const context = this.context!, serial = this.serial
    // A browser that holds the sound back never answers.
    if (context.state !== 'running') await Promise.race([context.resume(), new Promise(resolve => setTimeout(resolve, 1000))])
    if (serial !== this.serial) return
    if (context.state !== 'running') return 'not-allowed'
    return new Promise<undefined>(resolve => {
      const source = context.createBufferSource(), end = () => {clearTimeout(this.timer); this.source = undefined; resolve(undefined)}
      source.buffer = sound
      source.connect(context.destination)
      source.onended = end
      this.timer = setTimeout(end, sound.duration * 1000 + 3000)
      this.source = source
      source.start()
    })
  }
  private device(text: string, language: string) {
    return new Promise<string | undefined>(resolve => {
      if (!window.speechSynthesis) return resolve('unsupported')
      const utterance = new SpeechSynthesisUtterance(text), serial = this.serial
      const end = (failed?: string) => {if (serial === this.serial) {clearTimeout(this.timer); resolve(failed)}}
      utterance.lang = spokenIn(text, language)
      utterance.onend = () => end()
      utterance.onerror = event => end(event.error)
      this.timer = setTimeout(() => {window.speechSynthesis.cancel(); end()}, Math.max(7000, text.length * 180))
      window.speechSynthesis.speak(utterance)
    })
  }
}

/** Chinese is told apart from the language of the screen: a voice for that one leaves it out. */
function spokenIn(text: string, screen: string) {
  return screen !== 'ja' && /\p{Script=Han}/u.test(text) && !/[\p{Script=Hangul}\p{Script=Hiragana}\p{Script=Katakana}]/u.test(text) ? 'zh-CN' : screen
}

function reason(code: string) {
  return code === 'not-allowed' ? say('브라우저가 소리를 막아 읽지 못했습니다. 화면을 한 번 누르면 다음부터 읽습니다.')
    : code === 'unsupported' ? say('이 브라우저는 소리 내어 읽기를 지원하지 않습니다.')
    : say('소리 내어 읽지 못했습니다: {error}', {error: code})
}

// What is read in one breath. The first is shorter, for the person waits until it is made.
const longest = 180, firstLongest = 90

/** The sentences of a text, and those that are too long in parts. A point within a number ends none. */
export function sentences(text: string): string[] {
  const clean = text.replace(/```[\s\S]*?```/g, '').replace(/\[([^\]]+)\]\([^)]+\)/g, '$1').replace(/[*#`|_]/g, '')
  const parts: string[] = []
  for (let rest of clean.match(/\S[\s\S]*?(?:[.!?…]+["'”’)]*(?=\s|$)|[。！？]+|$)/g) ?? []) {
    for (let most = parts.length ? longest : firstLongest; rest.length > most; most = longest) {
      const head = rest.slice(0, most), comma = Math.max(head.lastIndexOf(', '), head.lastIndexOf('、')), space = head.lastIndexOf(' ')
      const cut = comma > most / 3 ? comma + 1 : space > 0 ? space : most
      parts.push(rest.slice(0, cut).trim())
      rest = rest.slice(cut).trim()
    }
    parts.push(rest.trim())
  }
  return parts.filter(part => /[\p{L}\p{N}]/u.test(part))
}

/** Screen formatting is not speech; only new completed answers pass through this function. */
export function spokenSummary(markdown: string): string {
  const noCode = markdown.replace(/```[\s\S]*?(?:```|$)|~~~[\s\S]*?(?:~~~|$)/g, '')
  const text = noCode.replace(/^.*\|.*$/gm, '').replace(/!\[[^\]]*\]\([^)]*\)/g, '')
    .replace(/\[([^\]]+)\]\([^)]*\)/g, '$1').replace(/<[^>]+>/g, '')
    .replace(/(?:[A-Za-z]:[\\/]|\/)(?:[^\s\/\\]+[\/\\]){2,}[^\s]*/g, '')
    .replace(/^\s*(?:#{1,6}\s*|>\s*|[-*+]\s+|\d+[.)]\s+)/gm, '').replace(/[*_`~]/g, '')
    // The end of a line is a rest, as in a list or after a heading.
    .replace(/([^\s.,:;!?…。、：；！？])[^\S\n]*\n(?=\s*\S)/g, '$1.\n').replace(/\s+/g, ' ').trim()
  if (!text) return /```|~~~/.test(markdown) ? say('코드 내용은 화면에서 확인하세요') : say('화면에서 답을 확인해 주세요.')
  if (text.length <= 600) return text
  const cut = text.slice(0,600), boundary = Math.max(cut.lastIndexOf('. '), cut.lastIndexOf('。'), cut.lastIndexOf('! '), cut.lastIndexOf('? '))
  return boundary > 100 ? cut.slice(0,boundary+1) : cut.slice(0,Math.max(100,cut.lastIndexOf(' ')))
}
