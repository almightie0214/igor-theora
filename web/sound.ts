import { readPreference, savePreference } from './layout'

/** What a notice tells of: an answer is needed, or something ended. */
export type NoticeKind = 'ask' | 'done'

/** Sounds what the console told, once on this device however many screens are open. */
export function ring({kind, at}: {kind: NoticeKind; at: string}) {
  if (readPreference('theora.rung') === at) return
  savePreference('theora.rung', at)
  chime(kind)
}

/** Two rising tones ask for an answer, one low tone tells of an end. A browser keeps them silent until the person has touched the page once. */
export function chime(kind: NoticeKind) {
  const audio = new AudioContext(), level = audio.createGain()
  const tones = kind === 'ask' ? [660, 880] : [520], length = kind === 'ask' ? .12 : .35
  level.connect(audio.destination)
  tones.forEach((frequency, i) => {
    const tone = audio.createOscillator(), at = audio.currentTime + i * .13
    tone.frequency.value = frequency
    level.gain.setValueAtTime(.07, at)
    level.gain.exponentialRampToValueAtTime(.001, at + length)
    tone.connect(level)
    if (i === tones.length - 1) tone.onended = () => void audio.close()
    tone.start(at)
    tone.stop(at + length)
  })
}
