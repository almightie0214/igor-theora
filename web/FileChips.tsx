import { IconButton } from './icons'
import { say } from './text'

/** The files of a message, one chip each: a link to the file kept with the conversation, or, before the words are
 * sent, its name and a way to take it off. */
export function FileChips({files, remove}: {files: {name: string; url?: string}[]; remove?: (index: number) => void}) {
  return <div className="cchips files">{files.map(({name, url}, i) => <span className="cchip" key={i}>
    {url ? <a className="go" href={url} target="_blank" rel="noreferrer" title={name}><code>{name}</code></a> : <span className="go" title={name}><code>{name}</code></span>}
    {remove && <IconButton name="close" label={say('{name} 빼기', {name})} onClick={() => remove(i)}/>}
  </span>)}</div>
}
