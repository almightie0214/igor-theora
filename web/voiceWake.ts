import { say } from './text'
const trim = (text: string) => text.replace(/^[\s\p{P}]+|[\s\p{P}]+$/gu, '')

/** Match complete phrases at the start, never a substring inside a task instruction. */
export function wakeCommand(text: string, configured = say('테오라')): string | null {
  const original = trim(text)
  // Try the literal first: a custom phrase may itself begin with an attention filler.
  const values = [original, trim(original.replace(/^(?:헤이\s*|hey\s*|(?:어|음|저기)[\s,]+)/iu, ''))]
  const defaults = !configured.trim() || configured.trim() === say('테오라')
  const phrases = configured.split(',').map(trim).filter(Boolean).toSorted((a, b) => b.length - a.length)
  for (const value of values) {
    if (defaults || phrases.includes(say('테오라'))) {
      const match = /^(?:테오라|태오라|테올라|태올라|세오라|데오라|티오라|페오라|theora|siora|seora)(?:야|아|님|씨|가|는|이)?(?=$|[\s\p{P}])/iu.exec(value)
      if (match) return trim(value.slice(match[0].length))
      if (defaults) continue
    }
    for (const phrase of phrases) {
      if (!value.toLowerCase().startsWith(phrase.toLowerCase())) continue
      let rest = value.slice(phrase.length)
      if (/\p{Script=Hangul}$/u.test(phrase)) rest = rest.replace(/^(?:야|아|님|씨)(?=$|[\s\p{P}])/u, '')
      if (!rest || /^[\s\p{P}]/u.test(rest)) return trim(rest)
    }
  }
  return null
}

export function voiceControl(text: string): 'off' | 'standby' | 'on' | undefined {
  const value = trim(text).toLowerCase().replace(/\s+/g, ' ')
  // Anchors keep quoted control phrases inside longer task requests from taking over.
  if (/^(?:음성(?:\s*(?:모드|대화))?\s*(?:꺼(?:\s*(?:줘|주세요))?|(?:종료|일시\s*정지)(?:\s*해\s*(?:줘|주세요))?|(?:끝내|멈춰)(?:\s*(?:줘|주세요))?)|잠시\s*멈춰|그만\s*(?:들을게|들어)|(?:stop|turn off|pause|disable) voice(?: mode)?)$/.test(value)) return 'off'
  if (/^(?:(?:호출어\s*대기(?:\s*모드)?(?:로)?|대기\s*모드(?:로)?|테오라\s*대기)(?:\s*(?:전환(?:해)?|바꿔|해)?\s*(?:줘|주세요)?)?|잠깐\s*쉬어|standby(?: mode)?|sleep(?: voice mode)?)$/.test(value)) return 'standby'
  if (/^(?:음성(?:\s*(?:모드|대화))?\s*켜(?:\s*(?:줘|주세요))?|듣기\s*시작(?:\s*해\s*(?:줘|주세요))?|(?:start|turn on|enable) voice(?: mode)?)$/.test(value)) return 'on'
}
