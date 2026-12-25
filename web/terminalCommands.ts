import type { IDisposable, IMarker, Terminal } from '@xterm/xterm'
import { oneLine } from './Secret'
import { filled } from './terminalMarks'
import { say } from './text'

/** A command that ended in a shell which marks where its commands begin and end. */
export interface Ran { command: string; exit: number; /** How long it took, where the shell tells it. */ ms?: number; output: () => string }

/** A place on the screen: the first row of its line, and how many letters of the line stand before it. A screen that gets narrower or wider folds a line elsewhere, but its letters stay. */
interface Place { at: IMarker; before: number }
interface Block extends Ran { at: IMarker; dot?: HTMLElement; parts: IDisposable[] }

interface Heard { began?: (command: string) => void; ended?: (command: Ran) => void }

/** Draws a dot beside every command that ended, and on the end of one that failed a button that asks why. */
export function followCommands(screen: Terminal, pressed: (command: Ran, dot: Element) => void, ask?: (command: Ran) => void, heard: Heard = {}) {
  // Where words are typed: after the prompt, and again after the shorter one of each further line.
  let typed: Place[] = [], running: {at: IMarker; from: IMarker; command: string} | undefined, blocks: Block[] = [], here: Block | undefined, newest: Ran | undefined
  const marker = (by = 0) => screen.registerMarker(by), buffer = () => screen.buffer.normal

  /** The letters of the screen from a row to a place. A long line that goes on over several rows is one. */
  function letters(from: number, end: number, endX = 0) {
    let text = ''
    for (let y = from; y < end || y === end && endX; y++) {
      const line = buffer().getLine(y)
      if (!line) break
      const last = y === end, goesOn = buffer().getLine(y + 1)?.isWrapped && (y + 1 < end || y + 1 === end && endX > 0)
      text += line.translateToString(!goesOn && !last, 0, last ? endX : filled(line, goesOn)) + (goesOn || last ? '' : '\n')
    }
    return text
  }
  function cursor(): Place {
    const end = buffer().baseY + buffer().cursorY
    let from = end
    while (from > 0 && buffer().getLine(from)?.isWrapped) from--
    return {at: marker(from - end), before: letters(from, end, buffer().cursorX).length}
  }
  /** The letters from a row to a place. */
  function lettersTo({at, before}: Place, from: number) {
    let end = at.line + 1
    while (buffer().getLine(end)?.isWrapped) end++
    return letters(from, at.line) + letters(at.line, end).slice(0, before)
  }
  function began(told?: string) {
    const from = marker(), lines = typed.filter(({at}) => !at.isDisposed)
    const command = told ?? lines.map(({at, before}, i) => letters(at.line, lines[i + 1]?.at.line ?? from.line).slice(before).trimEnd()).join('\n')
    typed = []
    if (!lines.length || !command.trim()) return
    running = {at: lines[0].at, from, command: command.trim()}
    heard.began?.(running.command)
  }
  function ended(exit: number, ms?: number) {
    if (!running) return
    const {at, from, command} = running, to = cursor(), x = buffer().cursorX
    running = undefined
    // One that emptied the screen has no place on it any more.
    if (at.isDisposed || at.line >= to.at.line && x === 0) return tell({command, exit, ms, output: () => ''})
    // What has left the top of the screen for good is not there to copy.
    const block: Block = {at, command, exit, ms, parts: [at, from, to.at], output: () => to.at.isDisposed ? '' : lettersTo(to, Math.max(0, from.line)).trimEnd()}
    blocks.push(block)
    tell(block)
    at.onDispose(() => { blocks = blocks.filter(b => b !== block); if (here === block) here = undefined })
    draw(block, at, 'left', () => {
      const dot = document.createElement('button')
      dot.className = exit ? 'tdot bad' : 'tdot'
      dot.ariaLabel = say('명령') + ' · ' + oneLine(command)
      dot.onclick = () => pressed(block, dot)
      if (here === block) dot.classList.add('here')
      return block.dot = dot
    })
    if (exit && ask) draw(block, marker(x ? 0 : -1), 'right', () => {
      const why = document.createElement('button')
      why.className = 'btn twhy'
      why.textContent = say('원인 묻기')
      why.onclick = () => ask(block)
      return why
    })
  }
  function tell(ran: Ran) {
    newest = ran
    heard.ended?.(ran)
  }
  function draw(block: Block, marker: IMarker, anchor: 'left' | 'right', make: () => HTMLElement) {
    const place = screen.registerDecoration({marker, anchor, layer: 'top'})
    if (!place) return
    block.parts.push(marker, place)
    place.onRender(element => {
      if (anchor === 'right') element.style.right = '0'
      if (element.firstChild) return
      element.classList.add('tcmd')
      const button = make() as HTMLButtonElement
      button.type = 'button'
      // The terminal would begin to select words under it.
      button.onmousedown = e => { e.preventDefault(); e.stopPropagation() }
      element.append(button)
    })
  }
  const mine = screen.parser.registerOscHandler(133, data => {
    const [kind, ...rest] = data.split(';')
    if (screen.buffer.active.type === 'alternate') return true
    if (kind === 'A') {
      typed = []
      // What stood where the prompt stands now, or under it, was wiped away: a shell on Windows clears its screen row by row.
      const now = buffer().baseY + buffer().cursorY
      for (const block of blocks.filter(b => b.at.line >= now)) for (const part of block.parts) part.dispose()
    }
    else if (kind === 'B') typed.push(cursor())
    else if (kind === 'C') {
      const told = rest.find(part => part.startsWith('cmdline_url='))?.slice(12)
      try { began(told && decodeURIComponent(told)) } catch { began() }
    } else if (kind === 'D') ended(Number(rest[0]) || 0, rest[1] ? Number(rest[1]) : undefined)
    return true
  })
  function mark(next?: Block) {
    here?.dot?.classList.remove('here')
    here = next
    here?.dot?.classList.add('here')
  }
  return {
    /** Goes to the command before or after the one the person went to last. After the newest comes the prompt. */
    step(by: number) {
      const list = blocks.toSorted((a, b) => a.at.line - b.at.line), i = here ? list.indexOf(here) + by : by < 0 ? list.length - 1 : list.length
      if (i < 0) return
      mark(list[i])
      if (!here) return screen.scrollToBottom()
      const {line} = here.at, top = buffer().viewportY
      if (line <= top || line >= top + screen.rows - 2) screen.scrollToLine(Math.max(0, line - 1))
    },
    /** Whether the shell marks its commands. */
    any: () => blocks.length > 0,
    /** What stands after the prompt, where the shell marks that. */
    typed() {
      const at = typed.at(-1)
      if (!at || at.at.isDisposed) return
      return letters(at.at.line, buffer().baseY + buffer().cursorY, buffer().cursorX).slice(at.before).trim()
    },
    running: () => running?.command,
    /** The last run of a command, once it ended. */
    last: (command: string) => newest?.command === command ? newest : blocks.findLast(block => block.command === command),
    leave: () => mark(),
    clear() {
      for (const {parts} of blocks) for (const part of parts) part.dispose()
      blocks = []
      typed = []
      running = here = newest = undefined
    },
    dispose: () => mine.dispose(),
  }
}
