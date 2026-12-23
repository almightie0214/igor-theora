import { useEffect, useState } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { errorText } from './api'
import { IconButton } from './icons'
import { withSecrets } from './Secret'
import { say } from './text'

interface Attached { name: string; url: string }

/** The files of a message, one chip each. Text opens over the page and a PDF in its own tab. Before the words are
 * sent a file can be taken off, and text can go into the box as words. */
export function FileChips({files, remove, unfold}: {files: Attached[]; remove?: (index: number) => void; unfold?: (index: number, text: string) => void}) {
  const [open, setOpen] = useState<number>()
  return <div className="cchips files">{files.map(({name, url}, i) => <span className="cchip" key={i}>
    {/\.pdf$/i.test(url) ? <a className="go" href={url} target="_blank" rel="noreferrer" title={name}><code>{name}</code></a>
      : <button type="button" className="go" title={name} onClick={() => setOpen(i)}><code>{name}</code></button>}
    {remove && <IconButton name="close" label={say('{name} 빼기', {name})} onClick={() => remove(i)}/>}
  </span>)}
    {open !== undefined && files[open] && <TextWindow file={files[open]} close={() => setOpen(undefined)} unfold={unfold && (text => {setOpen(undefined); unfold(open, text)})}/>}
  </div>
}

export function TextWindow({file, close, unfold}: {file: Attached; close: () => void; unfold?: (text: string) => void}) {
  const [text, setText] = useState<string>()
  const [error, setError] = useState('')
  useEffect(() => {
    const leaving = new AbortController()
    fetch(file.url, {signal: leaving.signal}).then(async r => {
      const body = await r.text()
      if (!r.ok) throw new Error(body)
      setText(body)
    }).catch(e => {if (!leaving.signal.aborted) setError(errorText(e))})
    return () => leaving.abort()
  }, [file.url])
  return <Dialog isOpen className="find-win" aria-label={file.name} onOpenChange={open => {if (!open) close()}}>
    <header className="search-line file-head"><b>{file.name}</b>{unfold && <button className="btn" disabled={text === undefined} onClick={() => unfold(text!)}>{say('글로 풀기')}</button>}
      <IconButton name="close" label={say('닫기')} onClick={close}/></header>
    {error ? <p className="pick-none" role="alert">{error}</p> : <pre className="file-text">{withSecrets(text ?? '')}</pre>}
  </Dialog>
}
