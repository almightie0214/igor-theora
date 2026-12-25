import type { IBuffer, IBufferLine, Terminal } from '@xterm/xterm'
import type { Point } from './menu'
import { links, targetOf, type Target } from './open'

/** Cells side by side in one row of the output. */
interface Strip { x: number; y: number; width: number }

/** How many cells of a row hold its words. A wide letter that had no room at the end of the row left its last cell empty. */
export const filled = (row: IBufferLine, goesOn?: boolean) => goesOn && !row.getCell(row.length - 1)!.getChars() ? row.length - 1 : row.length

/** What the pattern finds in the line of output that has row y, and the row after that line: a long one goes on over several. */
function inLine(buffer: IBuffer, y: number, pattern: RegExp) {
  let from = y, end = y + 1, text = ''
  while (from > 0 && buffer.getLine(from)?.isWrapped) from--
  while (buffer.getLine(end)?.isWrapped) end++
  for (let row = from; row < end; row++) { const line = buffer.getLine(row); if (line) text += line.translateToString(false, 0, filled(line, row + 1 < end)) }
  const matches = [...text.matchAll(pattern)]
  // A wide letter takes two cells and an accented one can be several units long, so a place in the text is not yet a cell.
  const cells: Strip[] = []
  if (matches.length) for (let row = from; row < end; row++) {
    const line = buffer.getLine(row)!
    for (let x = 0; x < filled(line, row + 1 < end); x++) {
      const cell = line.getCell(x)!, width = cell.getWidth()
      if (width) for (let n = cell.getChars().length || 1; n; n--) cells.push({x, y: row, width})
    }
  }
  return {end, found: matches.map(match => {
    const strips: Strip[] = []
    for (const cell of cells.slice(match.index, match.index + match[0].length)) {
      const last = strips.at(-1)
      if (last?.y === cell.y) last.width = cell.x + cell.width - last.x
      else strips.push({...cell})
    }
    return {match, strips}
  })}
}

/** Draws over the output what can be pressed and what is looked for: xterm itself underlines a link only under the pointer. */
export function markOutput(screen: Terminal, open: (e: MouseEvent, link: Target) => void) {
  const layer = document.createElement('div')
  layer.className = 'term-marks'
  screen.element!.querySelector('.xterm-screen')!.append(layer)
  let words: RegExp | undefined, found: Strip[][] = [], here = -1, drawn = ''
  const linksAt = (y: number) => inLine(screen.buffer.active, y, links).found.flatMap(({match, strips}) => { const to = targetOf(match[0]); return to ? [{match, strips, to}] : [] })
  function draw() {
    const buffer = screen.buffer.active, top = buffer.viewportY, bottom = Math.min(top + screen.rows, buffer.length)
    const marks: [kind: string, strip: Strip][] = []
    for (let y = top; y < bottom;) {
      const line = inLine(buffer, y, links)
      for (const {strips} of line.found) marks.push(...strips.map((s): [string, Strip] => ['link', s]))
      y = line.end
    }
    found.forEach((strips, i) => marks.push(...strips.map((s): [string, Strip] => [i === here ? 'hit here' : 'hit', s])))
    const visible = marks.filter(([, s]) => s.y >= top && s.y < bottom)
    const now = JSON.stringify([visible, top, screen.cols, screen.rows])
    if (now === drawn) return
    drawn = now
    layer.replaceChildren(...visible.map(([kind, {x, y, width}]) => {
      const mark = document.createElement('i')
      mark.className = kind
      Object.assign(mark.style, {left: x / screen.cols * 100 + '%', width: width / screen.cols * 100 + '%',
        top: (y - top) / screen.rows * 100 + '%', height: 100 / screen.rows + '%'})
      return mark
    }))
  }
  function search() {
    const buffer = screen.buffer.active
    found = []
    if (words) for (let y = 0; y < buffer.length;) {
      const line = inLine(buffer, y, words)
      found.push(...line.found.map(f => f.strips))
      y = line.end
    }
  }
  /** Which result is shown, of how many. */
  function go(to: number): [number, number] {
    here = found.length ? (to + found.length) % found.length : -1
    const y = found[here]?.[0].y, top = screen.buffer.active.viewportY
    if (y !== undefined && (y < top || y >= top + screen.rows)) screen.scrollToLine(Math.max(0, y - (screen.rows >> 1)))
    draw()
    return [here + 1, found.length]
  }
  // xterm does not call it rendering when only its size changes.
  const parts = [screen.onRender(draw), screen.onResize(draw), screen.registerLinkProvider({provideLinks(y, give) {
    give(linksAt(y - 1).map(({match, strips, to}) => {
      const first = strips[0], last = strips.at(-1)!
      return {text: match[0], range: {start: {x: first.x + 1, y: first.y + 1}, end: {x: last.x + last.width, y: last.y + 1}}, activate: e => open(e, to)}
    }))
  }})]
  return {
    /** The link under a place of the window. */
    linkAt({x, y}: Point): Target | undefined {
      const {left, top, width, height} = layer.getBoundingClientRect()
      const column = Math.floor((x - left) / width * screen.cols), row = screen.buffer.active.viewportY + Math.floor((y - top) / height * screen.rows)
      return linksAt(row).find(({strips}) => strips.some(s => s.y === row && column >= s.x && column < s.x + s.width))?.to
    },
    /** Looks for the words from the newest output up. */
    find(text: string) {
      words = text ? new RegExp(text.replace(/[\\^$.*+?()[\]{}|]/g, '\\$&'), 'giu') : undefined
      search()
      return go(found.length - 1)
    },
    step: (by: number) => go(here + by),
    /** Counts what new output added, without moving. */
    again(): [number, number] {
      search()
      here = here < 0 ? found.length - 1 : Math.min(here, found.length - 1)
      draw()
      return [here + 1, found.length]
    },
    dispose() { for (const part of parts) part.dispose() },
  }
}
