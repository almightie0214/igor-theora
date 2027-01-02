import { useSyncExternalStore } from 'react'
import { dropPreference, readPreference, savePreference } from './layout'

/** How this device alone shows the console: what depends on its screen, the eyes before it and the fonts it has. */
const first = {
  /** How large all the letters are, told by the words of a conversation in pixels, and how wide those run. */
  size: 14, width: 'normal' as 'normal' | 'wide' | 'full',
  /** The fonts of the words and of code, by name; empty for the console's own. */
  font: '', mono: '',
  /** The letters of a terminal alone, in pixels; 0 while they go with all the others. */
  terminal: 0,
  /** What names the person's work, or tells what it costs, is painted over while others look at the screen: all that has the class priv. */
  hide: false,
}
export type Look = typeof first
export const ownFont = {font: 'Pretendard', mono: 'JetBrains Mono'}
export const terminalSizes = [11, 12, 13, 14, 16]
// Beside the widest there is still room for the list of the person's words.
const widths: Record<Look['width'], string> = {normal: '760px', wide: '1040px', full: '9999px'}

const key = 'theora.look', root = document.documentElement
const read = (): Look => ({...first, ...JSON.parse(readPreference(key) ?? '{}')})
let look = read()
const readers = new Set<() => void>()

function draw() {
  const put = (name: string, value: string) => value ? root.style.setProperty(name, value) : root.style.removeProperty(name)
  // The styles measure all letters by those of the page (console.css). --text says the same as a number, for what is counted from it.
  const scale = look.size / first.size
  put('font-size', 16 * scale + 'px')
  put('--text', String(scale))
  put('--chat-w', widths[look.width])
  put('--term-size', look.terminal ? look.terminal + 'px' : '')
  put('--own-sans', look.font && JSON.stringify(look.font))
  put('--own-mono', look.mono && JSON.stringify(look.mono))
  root.toggleAttribute('data-hide', look.hide)
  for (const tell of readers) tell()
}
draw()
// Another window of this device changed it.
addEventListener('storage', e => { if (e.key === key || e.key === null) { look = read(); draw() } })

export function setLook(change: Partial<Look>) {
  look = {...look, ...change}
  const chosen = Object.entries(look).filter(([name, value]) => value !== first[name as keyof Look])
  if (chosen.length) savePreference(key, JSON.stringify(Object.fromEntries(chosen)))
  else dropPreference(key)
  draw()
}
export const lookNow = () => look
/** A name for a sentence that is no element of its own. */
export const hidden = (name: string) => look.hide ? '••••' : name
export const useLook = () => useSyncExternalStore(tell => { readers.add(tell); return () => { readers.delete(tell) } }, lookNow)
/** How much larger the letters are than they are at first, for what is laid out by numbers instead of the styles. */
export const useTextScale = () => useLook().size / first.size

/** Whether this device has the font. A browser can say yes to any name, but without the font two others beside it show, each at its own width. */
export function hasFont(name: string) {
  const pen = document.createElement('canvas').getContext('2d')
  if (!name || !pen) return true
  const width = (other: string) => { pen.font = '40px ' + JSON.stringify(name) + ',' + other; return pen.measureText('mmmWWWlliiQ@').width }
  return width('monospace') === width('serif')
}

/** Tells when the colours or fonts of the page change, for what is drawn outside its styles. */
export function watchPage(change: () => void) {
  const watch = new MutationObserver(change)
  watch.observe(root, {attributes: true, attributeFilter: ['class', 'style', 'data-accent', 'data-diff']})
  return () => watch.disconnect()
}
export const pageLook = () => [root.className, root.style.cssText, root.dataset.accent, root.dataset.diff].join()
