import { say } from './text'

/** Device speech stays in short chunks; a missing Safari end event cannot hold the microphone forever. */
export class VoiceSpeech {
  private serial = 0
  private timer?: ReturnType<typeof setTimeout>
  private done?: (failed?: string) => void
  unlock() {
    if (!window.speechSynthesis) return
    const utterance = new SpeechSynthesisUtterance(' ')
    utterance.volume = 0
    window.speechSynthesis.speak(utterance)
  }
  cancel() {
    this.serial++
    clearTimeout(this.timer)
    window.speechSynthesis?.cancel()
    this.done?.(); this.done = undefined
  }
  /** Ends with what kept the browser from speaking, if anything did. */
  speak(text: string, language: string): Promise<string | undefined> {
    this.cancel()
    const serial = this.serial
    const clean = text.replace(/```[\s\S]*?```/g, '').replace(/\[([^\]]+)\]\([^)]+\)/g, '$1').replace(/[*#`|_]/g, '')
    const sentences = clean.match(/[^.!?。！？]+[.!?。！？]?/g) ?? [clean]
    const chunks = sentences.flatMap(sentence => sentence.match(/[\s\S]{1,180}/g) ?? [])
    return new Promise(resolve => {
      this.done = resolve
      const next = () => {
        if (serial !== this.serial) return
        clearTimeout(this.timer)
        const chunk = chunks.shift()
        if (!chunk) {this.done = undefined; resolve(undefined); return}
        const utterance = new SpeechSynthesisUtterance(chunk.trim())
        utterance.lang = language
        let ended = false
        const finish = () => { if (!ended) {ended = true; next()} }
        utterance.onend = finish
        utterance.onerror = event => {
          if (ended || serial !== this.serial) return
          ended = true; clearTimeout(this.timer); this.done = undefined
          resolve(event.error)
        }
        this.timer = setTimeout(() => {window.speechSynthesis.cancel(); finish()}, Math.max(7000, chunk.length * 180))
        window.speechSynthesis.speak(utterance)
      }
      next()
    })
  }
}

/** Screen formatting is not speech; only new completed answers pass through this function. */
export function spokenSummary(markdown: string): string {
  const noCode = markdown.replace(/```[\s\S]*?(?:```|$)|~~~[\s\S]*?(?:~~~|$)/g, '')
  const text = noCode.replace(/^.*\|.*$/gm, '').replace(/!\[[^\]]*\]\([^)]*\)/g, '')
    .replace(/\[([^\]]+)\]\([^)]*\)/g, '$1').replace(/<[^>]+>/g, '')
    .replace(/(?:[A-Za-z]:[\\/]|\/)(?:[^\s\/\\]+[\/\\]){2,}[^\s]*/g, '')
    .replace(/^\s*(?:#{1,6}\s*|>\s*|[-*+]\s+|\d+[.)]\s+)/gm, '').replace(/[*_`~]/g, '').replace(/\s+/g, ' ').trim()
  if (!text) return /```|~~~/.test(markdown) ? say('코드 내용은 화면에서 확인하세요') : say('화면에서 답을 확인해 주세요.')
  if (text.length <= 600) return text
  const cut = text.slice(0,600), boundary = Math.max(cut.lastIndexOf('. '), cut.lastIndexOf('。'), cut.lastIndexOf('! '), cut.lastIndexOf('? '))
  return boundary > 100 ? cut.slice(0,boundary+1) : cut.slice(0,Math.max(100,cut.lastIndexOf(' ')))
}
