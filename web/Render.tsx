import { useEffect, useMemo, useRef, useState, useSyncExternalStore, type ReactNode } from 'react'
import { conversationEndpoint } from './api'
import type { View } from './conversation'
import { IconButton } from './icons'
import { useRead } from './useRead'

/** A drawing the assistant made: show_visual arguments, or a canvas frame put from them. */
export interface Visual { id: number; title: string; html: string }

// No network, no console cookies or API: an opaque origin (no allow-same-origin) and a policy that only runs inline code.
const policy = "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: blob:"
// Colours a drawing may use, named as the assistant is told, read from the console's own variables.
const colours = {bg: 'raised', ink: 'ink', soft: 'soft', muted: 'muted', accent: 'accent-fg', ok: 'ok', warn: 'warn', err: 'err', recess: 'recess'}

function watchTheme(change: () => void) {
  const watch = new MutationObserver(change)
  watch.observe(document.documentElement, {attributes: true, attributeFilter: ['class']})
  return () => watch.disconnect()
}

/** The document a drawing runs in: the theme as CSS variables, then the drawing, then a script that reports its height. */
export function renderDocument(html: string, noScroll = false) {
  const style = getComputedStyle(document.documentElement)
  const vars = Object.entries(colours).map(([name, from]) => `--${name}:${style.getPropertyValue('--' + from).trim()}`).join(';')
  const dark = document.documentElement.classList.contains('dark')
  return `<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="${policy}">`
    + `<style>:root{${vars};--line:color-mix(in oklab,var(--ink) ${style.getPropertyValue('--line-mix').trim() || '14%'},transparent);color-scheme:${dark ? 'dark' : 'light'}}`
    + `html,body{margin:0;background:var(--bg);color:var(--ink);font:13px/1.5 "Malgun Gothic",system-ui,sans-serif}body{display:flow-root}${noScroll ? 'html{overflow:hidden}' : ''}</style></head>`
    + `<body>${html}<script>const post=()=>parent.postMessage({rendH:Math.ceil(document.body.getBoundingClientRect().height)},'*');new ResizeObserver(post).observe(document.body);post()</script></body></html>`
}

/** The one renderer for model-made HTML and SVG: the chat, the file view and the canvas all draw through it.
 * fit grows the frame to the drawing's height (up to 1200px); clip fills its box; neither fills a flush panel. */
export function Render({html, title, size}: {html: string; title: string; size?: 'fit' | 'clip'}) {
  const theme = useSyncExternalStore(watchTheme, () => document.documentElement.className)
  const doc = useMemo(() => renderDocument(html, !!size), [html, size, theme])
  const frame = useRef<HTMLIFrameElement>(null)
  const [height, setHeight] = useState<number>()
  useEffect(() => {
    if (size !== 'fit') return
    // Only the height crosses back, and only from this frame.
    const take = (e: MessageEvent) => {
      if (e.source && e.source === frame.current?.contentWindow && typeof e.data?.rendH === 'number') setHeight(Math.min(e.data.rendH, 1200))
    }
    addEventListener('message', take)
    return () => removeEventListener('message', take)
  }, [size])
  return <iframe ref={frame} className={'rend ' + (size ?? '')} sandbox="allow-scripts" title={title} srcDoc={doc} style={height ? {height} : undefined}/>
}

export const fileName = (title: string) => title.trim().split(/\s+/).join('-')

/** Downloads a drawing as the page it runs in. */
export function DownloadButton({visual}: {visual: Omit<Visual, 'id'>}) {
  return <IconButton name="dl" label="html 받기" onClick={() => {
    const a = document.createElement('a')
    a.href = URL.createObjectURL(new Blob([renderDocument(visual.html)], {type: 'text/html'}))
    a.download = fileName(visual.title) + '.html'
    a.click()
    setTimeout(() => URL.revokeObjectURL(a.href), 1000)
  }}/>
}

/** A drawing in the chat, with its three actions. */
export function VisualFigure({visual, big, toCanvas}: {visual: Visual; big: () => void; toCanvas: () => void}) {
  return <figure className="vis"><div className="vh"><span className="t">{visual.title}</span>
    <IconButton name="expand" label="크게" onClick={big}/><IconButton name="tocanvas" label="캔버스에 넣기" onClick={toCanvas}/><DownloadButton visual={visual}/></div>
    <Render html={visual.html} title={visual.title} size="fit"/></figure>
}

/** A drawing opened big in the panel. One the chat has not loaded is read from its place in the conversation. */
export function VisualView({conversation, id, known, head, toCanvas}: {
  conversation: string; id: number; known?: Visual; head: (title: string, extra: ReactNode) => ReactNode; toCanvas: (v: Visual) => void
}) {
  const read = useRead<View>(known ? '' : conversationEndpoint(conversation) + '?before=' + (id + 1) + '&limit=1&refresh=1', '')
  const visual = known || read?.data?.items.flatMap(i => i.calls || []).find(c => c.visual?.id === id)?.visual
  return <>{head(visual?.title || '시각화', visual && <><IconButton name="tocanvas" label="캔버스에 넣기" onClick={() => toCanvas(visual)}/><DownloadButton visual={visual}/></>)}
    <div className="pbody">{visual ? <Render html={visual.html} title={visual.title} size="fit"/>
      : read?.error ? <div role="alert" className="interp">{read.error}</div>
      : <div className="dim" role="status">{read?.data ? '이 그림을 찾을 수 없음' : '읽는 중…'}</div>}</div></>
}
