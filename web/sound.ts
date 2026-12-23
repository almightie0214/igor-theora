/** A short tone. A browser keeps it silent until the person has touched the page once. */
export function beep() {
  const audio = new AudioContext(), tone = audio.createOscillator(), level = audio.createGain()
  tone.frequency.value = 660
  level.gain.setValueAtTime(.08, audio.currentTime)
  level.gain.exponentialRampToValueAtTime(.001, audio.currentTime + .35)
  tone.connect(level).connect(audio.destination)
  tone.onended = () => void audio.close()
  tone.start()
  tone.stop(audio.currentTime + .35)
}
