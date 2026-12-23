import { Fragment, useState, type ReactNode } from 'react'
import { Icon } from './icons'
import { say } from './text'

// The keys of the services people use here, known by how they start. A digit tells one from a long name such as sk-some-long-name.
const keys = /\b((?:[srp]k[-_]|xai-|hf_|gh[pousr]_|github_pat_|glpat-|xox[abprs]-|AIza)(?=[\w-]*\d)[\w-]{16,}|AKIA[0-9A-Z]{16}|eyJ[\w-]{10,}\.[\w-]{10,}\.[\w-]{10,})(?![\w-])/

/** Draws a text with its keys and tokens under dots. Only the look changes: copying the words takes the key as it is. */
export function withSecrets(text: string, draw: (text: string) => ReactNode): ReactNode {
  const parts = text.split(keys)
  return parts.length === 1 ? draw(text) : parts.map((part, i) => i % 2 ? <Secret key={i} text={part}/> : <Fragment key={i}>{draw(part)}</Fragment>)
}

export const hideSecrets = (text: string) => text.replace(new RegExp(keys, 'g'), '••••••••')

function Secret({text}: {text: string}) {
  const [shown, setShown] = useState(false)
  const label = shown ? say('가리기') : say('값 보기')
  return <span className="secret"><span className={shown ? '' : 'masked'} aria-hidden={!shown}><span>{text}</span></span>
    <button type="button" title={label} aria-label={label} onClick={() => setShown(!shown)}><Icon name={shown ? 'eyeOff' : 'eye'}/></button></span>
}
