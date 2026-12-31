import { useEffect, useState } from 'react'
import { errorText } from './api'
import { consoleFetch } from './login'
import { Loading } from './Loading'
import { say } from './text'

/** Draws a PDF with the viewer of the browser. The page policy lets a frame show only what this page made, so it is read first. */
export function Pdf({url, name}: {url: string; name: string}) {
  const [made, setMade] = useState<{url?: string; error?: string}>({})
  const able = navigator.pdfViewerEnabled !== false
  useEffect(() => {
    if (!able) return
    const leaving = new AbortController()
    let mine = ''
    consoleFetch(url, {signal: leaving.signal}).then(async r => {
      if (!r.ok) throw new Error(await r.text())
      const blob = await r.blob()
      if (!leaving.signal.aborted) setMade({url: mine = URL.createObjectURL(blob)})
    }).catch(e => { if (!leaving.signal.aborted) setMade({error: errorText(e)}) })
    return () => { leaving.abort(); URL.revokeObjectURL(mine); setMade({}) }
  }, [url, able])
  if (made.error) return <p className="pick-none" role="alert">{made.error}</p>
  const none = <p className="pick-none">{say('이 브라우저는 PDF를 그리지 못합니다')} <a className="btn" href={url} download={name}>{say('받기')}</a></p>
  if (!able) return none
  return made.url ? <object className="pdf" type="application/pdf" data={made.url} aria-label={name}>{none}</object> : <Loading/>
}
