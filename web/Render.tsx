import { useEffect, useEffectEvent, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore, type ReactNode, type RefObject } from 'react'
import { conversationEndpoint, errorText, request } from './api'
import { downloadText } from './download'
import { IconButton } from './icons'
import { Loading } from './Loading'
import { asPng, copyPicture, pictureOf, savePicture } from './picture'
import { openUnder, type Line } from './PointMenu'
import { pageLook, watchPage } from './look'
import { language, say } from './text'
import { toast } from './Toast'

/** A drawing the assistant made with show_visual: the conversation view names it by event id and title. */
export interface Visual { id: number; title: string }
type Drawing = Visual & { html: string }

// A drawing never changes, so its markup is read once per page.
const drawings = new Map<string, Promise<Drawing>>()
function useDrawing(conversation: string, id: number) {
  const path = conversationEndpoint(conversation) + '/visuals/' + id
  const [got, setGot] = useState<{path: string; drawing?: Drawing; error?: string}>()
  useEffect(() => {
    let read = drawings.get(path)
    if (!read) {
      read = request<Drawing>(path)
      drawings.set(path, read)
      read.catch(() => drawings.delete(path))
    }
    let live = true
    read.then(drawing => live && setGot({path, drawing}), err => live && setGot({path, error: errorText(err)}))
    return () => { live = false }
  }, [path])
  return got?.path === path ? got : undefined
}

function Pending({error}: {error?: string}) {
  return error ? <div role="alert" className="interp">{error}</div> : <Loading/>
}

// No network, no console cookies or API: an opaque origin (no allow-same-origin) and a policy that only runs inline code.
const policy = "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: blob:"
// Colours a drawing may use, named as the assistant is told, read from the console's own variables.
const colours = {bg: 'raised', ink: 'ink', soft: 'soft', muted: 'muted', accent: 'accent-fg', ok: 'ok', warn: 'warn', err: 'err', recess: 'recess'}

/** The theme as CSS variables, and the words as they are without a style of their own. */
function drawingLook() {
  const style = getComputedStyle(document.documentElement)
  const vars = Object.entries(colours).map(([name, from]) => `--${name}:${style.getPropertyValue('--' + from).trim()}`).join(';')
  const dark = document.documentElement.classList.contains('dark')
  return `:root{${vars};--line:color-mix(in oklab,var(--ink) ${style.getPropertyValue('--line-mix').trim() || '14%'},transparent);color-scheme:${dark ? 'dark' : 'light'}}`
    + `:root,body{background:var(--bg);color:var(--ink);font:13px/1.5 ${style.getPropertyValue('--sans').replaceAll('<', '\\3c ')}}`
}

// Tells the height of the drawing, and how large a window of this size would have to be to show all there is; grown says that the drawing
// changed and not the window. It comes before the drawing, so no markup left open in the drawing takes it along. A browser draws no frame
// out of sight and lays none out while the console's own styles are on their way, so it also answers when asked about a size, once it has it.
const tell = `{let was='',tall=0,wait
  const root=document.documentElement,high=e=>Math.ceil(e.getBoundingClientRect().height)
  const post=()=>{if(!high(root)&&!root.getBoundingClientRect().width)return
    const now=innerWidth+'x'+innerHeight,h=root.scrollHeight>innerHeight?root.scrollHeight:high(root)
    parent.postMessage({rendH:high(document.body),seen:[innerWidth,innerHeight],whole:[root.scrollWidth,h],grown:was===now&&tall!==h},'*');was=now;tall=h}
  const answer=([w,h],tries)=>{clearTimeout(wait)
    if(Math.abs(innerWidth-w)<2&&Math.abs(innerHeight-h)<2&&root.getBoundingClientRect().width)post()
    else if(tries)wait=setTimeout(answer,50,[w,h],tries-1)}
  addEventListener('load',()=>{post();new ResizeObserver(post).observe(document.body);addEventListener('resize',post)})
  addEventListener('message',e=>{if(e.source===parent&&e.data?.size&&document.readyState==='complete')answer(e.data.size,100)})}`
// On the canvas the wheel and a finger go on to the board where nothing in the drawing scrolls that way.
const rolls = `{const ends=(e,d)=>{for(;e;e=e.parentElement){const o=getComputedStyle(e).overflowY
    if((e===document.documentElement?o!=='hidden':/auto|scroll/.test(o))&&(d<0?e.scrollTop>0:e.scrollTop+e.clientHeight<e.scrollHeight-1))return false}return true}
  const send=(how,by,at)=>parent.postMessage({roll:{how,by,at}},'*')
  addEventListener('wheel',e=>{if(e.defaultPrevented||!e.ctrlKey&&!ends(e.target,e.deltaY))return
    e.preventDefault();send(e.ctrlKey?'zoom':'wheel',[e.deltaX,e.deltaY],[e.clientX,e.clientY])},{passive:false})
  let last
  addEventListener('touchstart',e=>{last=e.touches.length===1&&!e.target.closest('input,select,textarea,[draggable=true]')?e.touches[0]:undefined},{passive:true})
  addEventListener('touchmove',e=>{const t=e.touches[0];if(!last||e.defaultPrevented)return
    const by=[t.screenX-last.screenX,t.screenY-last.screenY];last=t;if(!ends(e.target,-by[1]))return
    e.preventDefault();send('touch',by,[t.clientX,t.clientY])},{passive:false})}`

/** The document a drawing runs in: the look, what tells its size and what the person picks in it goes out by, then the drawing. */
export function renderDocument(html: string, noScroll = false, board = false) {
  return `<!doctype html><html lang="${language}"><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="${policy}">`
    + `<style>${drawingLook()}html,body{margin:0}body{display:flow-root}${noScroll ? 'html{overflow:hidden}' : ''}</style><script>const theora={pick:text=>parent.postMessage({pick:String(text)},'*')};${tell}${board ? rolls : ''}</script></head>`
    + `<body>${html}</body></html>`
}

export interface Size { w: number; h: number }
/** What the wheel or a finger did over a drawing on the canvas: how far, and where in the drawing. */
export interface Roll { how: 'wheel' | 'zoom' | 'touch'; by: [number, number]; at: [number, number] }
interface Told { doc: string; seen: [number, number]; whole: [number, number]; grown?: boolean }
const pair = (v: unknown): v is [number, number] => Array.isArray(v) && v.length === 2 && v.every(Number.isFinite)
// The window a screen of this width is looked at in: a phone's or a PC's. Parts as high as the window take this height.
const windowHigh = (width: number) => width < 600 ? 844 : 800
const near = (a: number, b: number) => Math.abs(a - b) <= 1

/** Finds how large a drawing is when none of it is cut, and says what height its frame has meanwhile. What it tells in the window
 * above counts: a part as high as the window grows with its frame, and would make it grow again. So a drawing that changes later is
 * put back in that window to be measured, unless it kept its height when its frame got it. A drawing that does not fit the width is
 * measured once more at the width it takes; done tells that this was the last. */
function useWhole(frame: RefObject<HTMLIFrameElement | null>, doc: string, width: number, whole?: (size: Size, done: boolean) => void) {
  const [tall, setTall] = useState<{doc: string; width: number; h: number}>()
  const wider = useRef(0), steady = useRef(false)
  const now = tall?.doc === doc && tall.width === width ? tall.h : undefined
  const weigh = useEffectEvent(({seen: [w, h], whole: [needs, high], grown}: Told) => {
    if (!whole) return
    const fits = near(w, width)
    if (!fits && !near(w, wider.current)) return
    if (!near(h, windowHigh(width))) {
      if (now === undefined || !near(h, now)) return
      if (!grown) { steady.current = near(high, now); return }
      if (!steady.current) return setTall(undefined)
    } else if (fits && needs > w + 1) {
      wider.current = Math.min(needs, 4096)
      return whole({w: wider.current, h: high}, false)
    }
    setTall(t => t?.doc === doc && t.width === width && t.h === high ? t : {doc, width, h: high})
    whole({w: fits ? width : wider.current, h: high}, true)
  })
  useLayoutEffect(() => { wider.current = 0 }, [doc, width])
  // Asked for every size the frame gets, and once the drawing has loaded.
  const ask = useEffectEvent(() => {
    const f = frame.current
    if (whole && f?.clientWidth) f.contentWindow?.postMessage({size: [f.clientWidth, f.clientHeight]}, '*')
  })
  useEffect(() => {
    const watch = new ResizeObserver(() => ask()), f = frame.current!
    watch.observe(f)
    f.addEventListener('load', ask)
    return () => { watch.disconnect(); f.removeEventListener('load', ask) }
  }, [])
  return {weigh, height: whole && (now ?? windowHigh(width))}
}

/** The one renderer for model-made HTML and SVG: the chat, the file view and the canvas all draw through it.
 * fit grows the frame to the drawing's height (up to 1200px); clip fills its box; neither fills a flush panel.
 * A clip with whole is told how large its box has to be at width to cut nothing; without, what is cut is scrolled to. roll takes what the
 * wheel does over it.
 * pick takes what the person picks in it: only while the frame has the focus, so no script does it by itself. */
export function Render({html, title, size, pick, width = 0, whole, roll}: {
  html: string; title: string; size?: 'fit' | 'clip'; pick?: (text: string) => void; width?: number; whole?: (size: Size, done: boolean) => void; roll?: (r: Roll) => void
}) {
  const theme = useSyncExternalStore(watchPage, pageLook), cutsNone = !!whole
  const doc = useMemo(() => renderDocument(html, size === 'fit' || cutsNone, size === 'clip'), [html, size, cutsNone, theme])
  const frame = useRef<HTMLIFrameElement>(null)
  const [fitted, setFitted] = useState<number>(), {weigh, height = fitted} = useWhole(frame, doc, width, whole), rolled = useEffectEvent((r: Roll) => roll?.(r))
  useEffect(() => {
    // Only its size and what is picked cross back, and only from this frame.
    const take = (e: MessageEvent) => {
      if (!e.source || e.source !== frame.current?.contentWindow) return
      if (size === 'fit' && typeof e.data?.rendH === 'number') setFitted(Math.min(e.data.rendH, 1200))
      if (pair(e.data?.seen) && pair(e.data.whole)) weigh({doc, seen: e.data.seen, whole: e.data.whole, grown: !!e.data.grown})
      if (pair(e.data?.roll?.by) && pair(e.data.roll.at)) rolled(e.data.roll)
      if (typeof e.data?.pick === 'string' && document.activeElement === frame.current) pick?.(e.data.pick.slice(0, 2000))
    }
    addEventListener('message', take)
    return () => removeEventListener('message', take)
  }, [size, pick, doc])
  return <iframe ref={frame} className={'rend ' + (size ?? '')} sandbox="allow-scripts" title={title} srcDoc={doc} style={height ? {height} : undefined}/>
}

export const fileName = (title: string) => title.trim().split(/\s+/).join('-')

/** Gets a drawing out: one that is a picture by itself as PNG, any other as the page it runs in, which no browser turns into a picture.
 * width is the one it is shown at. */
export function GetDrawing({title, html = '', image, width = 640}: {title: string; html?: string; image?: string; width?: number}) {
  return <IconButton name="dl" label={say('내보내기')} aria-haspopup="menu" onClick={e => {
    const url = image ?? pictureOf(html, width, drawingLook()), name = fileName(title)
    const page: Line = {name: say('HTML로 저장'), icon: 'dl', run: () => downloadText(name + '.html', renderDocument(html), 'text/html')}
    openUnder(e.currentTarget, title, [url ? pictureLines(name, () => asPng(url)) : [], image ? [] : [page]])
  }}/>
}
/** What can be done with a picture. It is drawn when a line is pressed. */
const pictureLines = (name: string, png: () => Promise<Blob>): Line[] => [
  {name: say('PNG로 저장'), icon: 'dl', run: () => savePicture(name, png())},
  {name: say('클립보드에 복사'), icon: 'copy', run: () => copyPicture(png()).then(() => toast(say('그림을 복사했습니다')))}]

/** A drawing in the chat, with its three actions. */
export function VisualFigure({conversation, visual, pick, big, toCanvas}: {conversation: string; visual: Visual; pick: (text: string) => void; big?: () => void; toCanvas?: () => void}) {
  const read = useDrawing(conversation, visual.id)
  return <figure className="vis"><div className="vh"><span className="t">{visual.title}</span>
    {big && <IconButton name="expand" label={say('크게')} onClick={big}/>}{toCanvas && <IconButton name="tocanvas" label={say('캔버스에 넣기')} onClick={toCanvas}/>}{read?.drawing && <GetDrawing {...read.drawing}/>}</div>
    {read?.drawing ? <Render html={read.drawing.html} title={visual.title} size="fit" pick={pick}/> : <Pending error={read?.error}/>}</figure>
}

/** A drawing opened big in the panel. */
export function VisualView({conversation, id, pick, toCanvas}: {conversation: string; id: number; pick: (v: Visual, text: string) => void; toCanvas: (v: Visual) => void}) {
  const read = useDrawing(conversation, id), drawing = read?.drawing
  return <><div className="fbar"><span className="what">{drawing?.title}</span>{drawing && <><IconButton name="tocanvas" label={say('캔버스에 넣기')} onClick={() => toCanvas(drawing)}/><GetDrawing {...drawing}/></>}</div>
    <div className="pbody">{drawing ? <Render html={drawing.html} title={drawing.title} size="fit" pick={text => pick(drawing, text)}/> : <Pending error={read?.error}/>}</div></>
}
