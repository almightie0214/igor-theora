import { useEffect, useState, useSyncExternalStore } from 'react'
import { errorText } from './api'
import { consoleFetch } from './login'
import type { DiagramReply, DiagramRequest } from './drawing'
import { CopyButton, IconButton } from './icons'
import { Viewer } from './ImageViewer'
import { lookNow, pageLook, watchPage } from './look'
import { oneLine } from './Secret'
import { say } from './text'

let page: Promise<Window> | undefined
/** The page that draws. It is made with the first diagram and stays: loading it is the slow part. */
function drawingPage() {
  // The console lets no frame go to an address, so that a drawing cannot take its own elsewhere: this one gets its words.
  return page ??= consoleFetch('/diagram.html').then(async answer => {
    if (!answer.ok) throw new Error('HTTP ' + answer.status)
    return answer.text()
  }).then(words => new Promise<Window>((resolve, reject) => {
    const frame = document.createElement('iframe')
    frame.srcdoc = words
    frame.className = 'drawing-page'
    frame.tabIndex = -1
    frame.setAttribute('aria-hidden', 'true')
    addEventListener('message', function ready(e) {
      if (e.source !== frame.contentWindow || e.data !== 'ready') return
      removeEventListener('message', ready)
      resolve(frame.contentWindow!)
    })
    // Its script has run by then, and its message is on the way.
    frame.onload = () => setTimeout(() => { reject(new Error(say('도표를 그리는 화면을 열지 못했습니다'))) }, 1000)
    document.body.append(frame)
  })).catch(e => { page = undefined; throw e })
}

const style = (name: string) => getComputedStyle(document.documentElement).getPropertyValue('--' + name).trim()
function look() {
  const [ink, muted, raised, recess] = ['ink', 'muted', 'raised', 'recess'].map(style)
  return {darkMode: document.documentElement.classList.contains('dark'), background: raised, fontFamily: style('sans'), fontSize: lookNow().size + 'px',
    primaryColor: recess, primaryTextColor: ink, primaryBorderColor: muted, secondaryColor: raised, tertiaryColor: raised, lineColor: muted, textColor: ink,
    noteBkgColor: recess, noteTextColor: ink, noteBorderColor: muted, edgeLabelBackground: raised, clusterBkg: raised, clusterBorder: muted}
}

let last = 0
const pictures = new Map<string, Promise<string>>()
async function draw(code: string) {
  const window = await drawingPage(), id = ++last
  const reply = await new Promise<DiagramReply>(resolve => {
    addEventListener('message', function take(e: MessageEvent<DiagramReply>) {
      if (e.source !== window || e.data.id !== id) return
      removeEventListener('message', take)
      resolve(e.data)
    })
    window.postMessage({id, code, look: look()} satisfies DiagramRequest, location.origin)
  })
  if (reply.error !== undefined) throw new Error(reply.error)
  // As a picture, the drawing can neither run a script nor ask for anything.
  return 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(reply.svg!)
}

/** A mermaid block as its picture, with the text one press away. What cannot be drawn shows its text and the reason. */
export default function Diagram({code}: {code: string}) {
  const theme = useSyncExternalStore(watchPage, pageLook)
  const [drawn, setDrawn] = useState<{picture?: string; error?: string}>({})
  const [asCode, setAsCode] = useState(false)
  const [big, setBig] = useState(false)
  useEffect(() => {
    let live = true
    const key = theme + '\n' + code
    if (!pictures.has(key)) pictures.set(key, draw(code))
    pictures.get(key)!.then(picture => live && setDrawn({picture}), e => {
      pictures.delete(key)
      if (live) setDrawn({error: errorText(e)})
    })
    return () => { live = false }
  }, [code, theme])
  const {picture, error} = drawn
  return <div className="cb fig">
    <div className="cbh"><span>{say('도표')}</span><span className="gap"/>
      {picture && <IconButton name={asCode ? 'graph' : 'code'} label={asCode ? say('그림으로 보기') : say('코드로 보기')} onClick={() => setAsCode(!asCode)}/>}
      <CopyButton text={code} label={say('코드 복사')}/>
      {picture && <IconButton name="expand" label={say('크게 보기')} onClick={() => setBig(true)}/>}</div>
    {error && <p role="alert">{say('도표를 그리지 못함 · {error}', {error})}</p>}
    {error || asCode ? <pre tabIndex={0}><code>{code}</code></pre> : <div className="draw">{picture && <img src={picture} alt={say('도표')}/>}</div>}
    {big && <Viewer images={[{url: picture!, name: say('도표'), about: say('도표 “{words}”', {words: oneLine(code).slice(0, 60)})}]} paper close={() => setBig(false)}/>}
  </div>
}
