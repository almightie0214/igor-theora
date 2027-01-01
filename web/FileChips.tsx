import { useEffect, useState } from 'react'
import { Dialog } from '@astryxdesign/core/Dialog'
import { errorText } from './api'
import { consoleFetch } from './login'
import { IconButton } from './icons'
import { Uploading } from './Loading'
import { Pdf } from './Pdf'
import { withSecrets } from './Secret'
import { say } from './text'

interface Attached { name: string; url: string; /** It is on its way to the server, where it is read from. */ arriving?: boolean }

/** The files of a message, one chip each. It opens over the page. Before the words are
 * sent a file can be taken off, and text can go into the box as words. */
export function FileChips({files, remove, unfold}: {files: Attached[]; remove?: (index: number) => void; unfold?: (index: number, text: string) => void}) {
  const [open, setOpen] = useState<number>()
  return <div className="cchips files">{files.map(({name, arriving}, i) => <span className="cchip" key={i}>
    {arriving && <Uploading name={name}/>}<button type="button" className="go" title={name} disabled={arriving} onClick={() => setOpen(i)}><code>{name}</code></button>
    {remove && <IconButton name="close" label={say('{name} 빼기', {name})} onClick={() => remove(i)}/>}
  </span>)}
    {open !== undefined && files[open] && (/\.pdf$/i.test(files[open].url) ? <PdfWindow file={files[open]} close={() => setOpen(undefined)}/>
      : <TextWindow file={files[open]} close={() => setOpen(undefined)} unfold={unfold && (text => {setOpen(undefined); unfold(open, text)})}/>)}
  </div>
}

const PdfWindow = ({file, close}: {file: Attached; close: () => void}) => <Dialog isOpen className="find-win pdf-win" aria-label={file.name} onOpenChange={open => {if (!open) close()}}>
  <header className="search-line file-head"><b>{file.name}</b><IconButton name="close" label={say('닫기')} onClick={close}/></header>
  <Pdf url={file.url} name={file.name}/>
</Dialog>

export function TextWindow({file, close, unfold}: {file: Attached; close: () => void; unfold?: (text: string) => void}) {
  const [text, setText] = useState<string>()
  const [error, setError] = useState('')
  useEffect(() => {
    const leaving = new AbortController()
    consoleFetch(file.url, {signal: leaving.signal}).then(async r => {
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
