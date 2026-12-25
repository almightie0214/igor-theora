import { Fragment, useState, type ReactNode } from 'react'
import pattern from '../core/store/keys.txt?raw'
import { Icon } from './icons'
import { say } from './text'

// The server hides keys by the same pattern in the short texts it makes. A digit tells a key from a long name such as sk-some-long-name.
const keys = new RegExp(pattern.trim(), 'g'), isKey = (text: string) => /^AKIA|\d/.test(text)

/** Draws a text with its keys and tokens under dots, and the words between with `draw`, which is told where they stand. Only the look changes: copying the words takes the key as it is. */
export function withSecrets(text: string, draw: (text: string, from: number) => ReactNode = text => text): ReactNode {
  const parts: string[] = []
  let from = 0
  for (const {0: key, index} of text.matchAll(keys)) if (isKey(key)) { parts.push(text.slice(from, index), key); from = index + key.length }
  if (!from) return draw(text, 0)
  let at = 0
  return [...parts, text.slice(from)].map((part, i) => {
    at += part.length
    return i % 2 ? <Secret key={i} text={part}/> : <Fragment key={i}>{draw(part, at - part.length)}</Fragment>
  })
}

/** The same where there is no place for the button that shows a key: in a line that is a button itself, or in a file. */
export const hideSecrets = (text: string) => text.replace(keys, key => isKey(key) ? '••••••••' : key)

/** Words as they were written, on one line: the name of a row, a chip or a tab. Whoever takes the row still gets the words themselves. */
export const oneLine = (text: string) => hideSecrets(text).replace(/\s+/g, ' ').trim()

/** Their start, for the pointer that rests on the line. The keys go first: one cut in half looks like no key. */
export const firstWords = (text: string) => hideSecrets(text).slice(0, 300)

function Secret({text}: {text: string}) {
  const [shown, setShown] = useState(false)
  const label = shown ? say('가리기') : say('값 보기')
  return <span className="secret"><span className={shown ? '' : 'masked'} aria-hidden={!shown}><span>{text}</span></span>
    <button type="button" title={label} aria-label={label} onClick={() => setShown(!shown)}><Icon name={shown ? 'eyeOff' : 'eye'}/></button></span>
}
