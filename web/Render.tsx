import { useEffect, useMemo, useRef, useState, useSyncExternalStore, type ReactNode } from 'react'
import { conversationEndpoint, errorText, request } from './api'
import { downloadText } from './download'
import { IconButton } from './icons'
import { Loading } from './Loading'
import { asPng, copyPicture, pictureOf, savePicture } from './picture'
import { openUnder, type Line } from './PointMenu'
import { say } from './text'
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

export function watchTheme(change: () => void) {
  const watch = new MutationObserver(change)
  watch.observe(document.documentElement, {attributes: true, attributeFilter: ['class']})
  return () => watch.disconnect()
}

/** The theme as CSS variables, and the words as they are without a style of their own. */
function drawingLook() {
  const style = getComputedStyle(document.documentElement)
  const vars = Object.entries(colours).map(([name, from]) => `--${name}:${style.getPropertyValue('--' + from).trim()}`).join(';')
  const dark = document.documentElement.classList.contains('dark')
  return `:root{${vars};--line:color-mix(in oklab,var(--ink) ${style.getPropertyValue('--line-mix').trim() || '14%'},transparent);color-scheme:${dark ? 'dark' : 'light'}}`
    + ':root,body{background:var(--bg);color:var(--ink);font:13px/1.5 "Malgun Gothic",system-ui,sans-serif}'
}

/** The document a drawing runs in: the look and what the person picks in it goes out by, then the drawing, then a script that reports its height. */
export function renderDocument(html: string, noScroll = false) {
  return `<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="${policy}">`
    + `<style>${drawingLook()}html,body{margin:0}body{display:flow-root}${noScroll ? 'html{overflow:hidden}' : ''}</style><script>const theora={pick:text=>parent.postMessage({pick:String(text)},'*')}</script></head>`
    + `<body>${html}<script>const post=()=>parent.postMessage({rendH:Math.ceil(document.body.getBoundingClientRect().height)},'*');new ResizeObserver(post).observe(document.body);post()</script></body></html>`
}

/** The one renderer for model-made HTML and SVG: the chat, the file view and the canvas all draw through it.
 * fit grows the frame to the drawing's height (up to 1200px); clip fills its box; neither fills a flush panel.
 * pick takes what the person picks in it: only while the frame has the focus, so no script does it by itself. */
export function Render({html, title, size, pick}: {html: string; title: string; size?: 'fit' | 'clip'; pick?: (text: string) => void}) {
  const theme = useSyncExternalStore(watchTheme, () => document.documentElement.className)
  const doc = useMemo(() => renderDocument(html, !!size), [html, size, theme])
  const frame = useRef<HTMLIFrameElement>(null)
  const [height, setHeight] = useState<number>()
  useEffect(() => {
    // Only its height and what is picked cross back, and only from this frame.
    const take = (e: MessageEvent) => {
      if (!e.source || e.source !== frame.current?.contentWindow) return
      if (size === 'fit' && typeof e.data?.rendH === 'number') setHeight(Math.min(e.data.rendH, 1200))
      if (typeof e.data?.pick === 'string' && document.activeElement === frame.current) pick?.(e.data.pick.slice(0, 2000))
    }
    addEventListener('message', take)
    return () => removeEventListener('message', take)
  }, [size, pick])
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
