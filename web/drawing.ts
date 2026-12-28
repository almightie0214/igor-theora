import mermaid from 'mermaid'

document.documentElement.lang = parent.document.documentElement.lang

export interface DiagramRequest { id: number; code: string; look: Record<string, string | boolean> }
export interface DiagramReply { id: number; svg?: string; error?: string }

// These would ask for the layout engine that is left out. See elk.ts.
const placed = Object.fromEntries(['flowchart', 'state', 'class', 'er', 'requirement', 'usecase', 'cynefin', 'block'].map(kind => [kind, {layout: 'dagre'}]))

/** Runs in a page of its own, which has no address and reaches nothing outside: it takes the text of a diagram and gives back its picture. */
let work = Promise.resolve()
addEventListener('message', ({data, origin}: MessageEvent<DiagramRequest>) => {
  if (origin !== self.origin) return
  // The look belongs to the whole library, so one diagram is drawn at a time.
  work = work.then(async () => parent.postMessage({id: data.id, ...await draw(data)} satisfies DiagramReply, origin))
})
parent.postMessage('ready', self.origin)

async function draw({id, code, look}: DiagramRequest) {
  try {
    mermaid.initialize({startOnLoad: false, suppressErrorRendering: true, securityLevel: 'strict', theme: 'base', look: 'classic', themeVariables: look, fontFamily: String(look.fontFamily), htmlLabels: false, ...placed})
    const holder = document.createElement('div')
    holder.innerHTML = (await mermaid.render('drawing-' + id, code)).svg
    const svg = holder.querySelector('svg')!, {width, height} = svg.viewBox.baseVal
    svg.setAttribute('width', String(Math.ceil(width)))
    svg.setAttribute('height', String(Math.ceil(height)))
    return {svg: new XMLSerializer().serializeToString(svg)}
  } catch (e) { return {error: e instanceof Error ? e.message : String(e)} }
}
