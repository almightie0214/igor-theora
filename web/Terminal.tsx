import { useContext, useEffect, useRef, useState } from 'react'
import { Terminal as XTerm } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import { useActions } from './actions'
import { conversationEndpoint } from './api'
import { Icon, IconButton } from './icons'
import { asksOut, Leads, linesFor, nameOf, open } from './open'
import { openMenu } from './PointMenu'
import { JobControls } from './Sandbox'
import { connectScreen } from './screen'
import { hideSecrets, oneLine } from './Secret'
import { offerSelection } from './selection'
import { markOutput } from './terminalMarks'
import type { Shells } from './useShells'
import { VisibleClock } from './VisibleClock'
import { WorkTime } from './Working'
import './terminal.css'
import { say } from './text'

const keys: [string, string, string][] = [['Esc', '\x1b', 'Esc'], ['Tab', '\t', 'Tab'], ['Ctrl', '', 'Ctrl'],
  ['←', '\x1b[D', say('왼쪽')], ['↑', '\x1b[A', say('위')], ['↓', '\x1b[B', say('아래')], ['→', '\x1b[C', say('오른쪽')]]

const css = (el: Element, name: string) => getComputedStyle(el).getPropertyValue(name).trim()
// The terminal draws its own scrollbar: the letters' colour in the strengths the page's bars have, as two hex digits after it.
const themeOf = (el: Element) => ({background: css(el, '--recess'), foreground: css(el, '--ink'), cursor: css(el, '--ink'),
  cursorAccent: css(el, '--recess'), selectionBackground: css(el, '--sel'),
  scrollbarSliderBackground: css(el, '--ink') + '2b', scrollbarSliderHoverBackground: css(el, '--ink') + '57', scrollbarSliderActiveBackground: css(el, '--ink') + '57'})

/** One tab's screen: xterm over the console's WebSocket. A read-only screen shows a command's output. */
function Screen({url, readOnly, phone, finding, closeFind, onEnd}: {
  url: string; readOnly: boolean; phone: boolean; finding: boolean; closeFind: () => void; onEnd: (why: string) => void
}) {
  const box = useRef<HTMLDivElement>(null)
  const term = useRef<XTerm>(null)
  const marks = useRef<ReturnType<typeof markOutput>>(null)
  const leads = useContext(Leads), latest = useRef({leads, onEnd})
  latest.current = {leads, onEnd}
  const [words, setWords] = useState('')
  const [at, setAt] = useState([0, 0])
  const send = useRef<(data: string) => void>(() => {})
  const ctrlNext = useRef(false)
  const [ctrl, setCtrl] = useState(false)
  const holdCtrl = (on: boolean) => { ctrlNext.current = on; setCtrl(on) }
  useEffect(() => {
    const host = box.current!
    const style = getComputedStyle(host), fontSize = parseFloat(style.fontSize) || 12
    // xterm's line height multiplies the font's own height; the view's CSS sets the row in pixels.
    const probe = host.appendChild(document.createElement('span'))
    probe.style.font = fontSize + 'px ' + style.fontFamily
    probe.textContent = 'W'
    const glyph = probe.getBoundingClientRect().height
    probe.remove()
    const screen = new XTerm({fontFamily: style.fontFamily, fontSize, lineHeight: glyph ? parseFloat(style.lineHeight) / glyph : 1.2, cursorBlink: !readOnly,
      disableStdin: readOnly, convertEol: readOnly, // a command prints to a pipe, where a line ends without a return
      cursorInactiveStyle: 'outline', theme: themeOf(host), scrollback: 5000})
    const fit = new FitAddon()
    screen.loadAddon(fit)
    screen.open(host)
    term.current = screen
    marks.current = markOutput(screen, (e, link) => { if (e.button !== 2) open(link, latest.current.leads, asksOut(e)) })
    // Off a link the right button does what the terminal itself makes of it.
    const menu = (e: MouseEvent) => {
      const link = marks.current?.linkAt({x: e.clientX, y: e.clientY})
      if (!link) return
      e.preventDefault()
      e.stopPropagation()
      openMenu(nameOf(link), {x: e.clientX, y: e.clientY}, linesFor(link, latest.current.leads))
    }
    host.addEventListener('contextmenu', menu, true)
    const recolor = new MutationObserver(() => { screen.options.theme = themeOf(host) })
    recolor.observe(document.documentElement, {attributes: true, attributeFilter: ['class']})
    const line = connectScreen(url, {
      opened: () => { if (!readOnly) line.send(JSON.stringify({cols: screen.cols, rows: screen.rows})) },
      data: (bytes, first) => { if (first) screen.reset(); screen.write(bytes) },
      end: why => latest.current.onEnd(why),
      lost: why => screen.write('\r\n\x1b[2m[' + say('연결 끊김') + why + ' · ' + say('다시 연결하는 중') + ']\x1b[0m\r\n'),
    })
    send.current = data => {
      // The console reads a message of at most 1 MiB; a long paste goes in pieces.
      const bytes = new TextEncoder().encode(data)
      for (let i = 0; i < bytes.length; i += 64 << 10) line.send(bytes.subarray(i, i + (64 << 10)))
    }
    const typed = screen.onData(data => {
      // The phone's Ctrl key applies to the next letter typed.
      if (ctrlNext.current && data.length === 1) {
        holdCtrl(false)
        data = String.fromCharCode(data.toUpperCase().charCodeAt(0) & 31)
      }
      send.current(data)
    })
    const resized = screen.onResize(({cols, rows}) => { if (!readOnly) line.send(JSON.stringify({cols, rows})) })
    const sized = new ResizeObserver(() => { if (host.clientWidth) fit.fit() })
    sized.observe(host)
    // Cells have a size only once xterm has drawn, after the observer's first call.
    const drawn = screen.onRender(() => { drawn.dispose(); if (host.clientWidth) fit.fit() })
    if (!readOnly && !phone) screen.focus()
    const withdraw = offerSelection(() => screen.getSelection())
    return () => {
      withdraw()
      host.removeEventListener('contextmenu', menu, true)
      line.close()
      sized.disconnect()
      recolor.disconnect()
      typed.dispose()
      resized.dispose()
      drawn.dispose()
      marks.current?.dispose()
      screen.dispose()
      marks.current = term.current = null
    }
  }, [url, readOnly, phone])
  useEffect(() => {
    if (!finding) return
    // A command can print without a pause: count again at most five times a second.
    let due = 0
    const printed = term.current!.onWriteParsed(() => {
      due ||= window.setTimeout(() => { due = 0; if (marks.current) setAt(marks.current.again()) }, 200)
    })
    return () => {
      printed.dispose()
      clearTimeout(due)
      marks.current?.find('')
      setWords('')
      term.current?.focus()
    }
  }, [finding])
  const step = (by: number) => { if (marks.current) setAt(marks.current.step(by)) }
  return <>
    {finding && <div className="tfind" role="search"><Icon name="search"/>
      <input autoFocus value={words} placeholder={say('찾기')} aria-label={say('터미널에서 찾기')}
        onChange={e => { setWords(e.target.value); if (marks.current) setAt(marks.current.find(e.target.value)) }}
        onKeyDown={e => {
          if (e.nativeEvent.isComposing || e.key !== 'Enter' && e.key !== 'Escape') return
          e.preventDefault()
          if (e.key === 'Escape') closeFind()
          else step(e.shiftKey ? 1 : -1)
        }}/>
      <span role="status">{words && at.join('/')}</span>
      <IconButton name="up" label={say('이전 결과') + ' · Enter'} onClick={() => step(-1)}/>
      <IconButton name="down" label={say('다음 결과') + ' · Shift+Enter'} onClick={() => step(1)}/>
      <IconButton name="close" label={say('닫기')} onClick={closeFind}/></div>}
    <div className="term" ref={box} role="textbox" aria-label={readOnly ? say('명령 출력 · 읽기 전용') : say('터미널')} aria-multiline="true" aria-readonly={readOnly || undefined}/>
    {phone && <div className="keyrow" role="toolbar" aria-label={say('터미널 키')}>{keys.map(([label, seq, name]) =>
      <button key={name} title={name} aria-label={name} disabled={readOnly} {...seq ? {} : {'aria-pressed': ctrl}}
        onMouseDown={e => e.preventDefault()} onClick={() => { if (seq) send.current(seq); else holdCtrl(!ctrl); term.current?.focus() }}>{label}</button>)}</div>}
  </>
}

/** One shell of a conversation, or what one command of its assistant prints, which takes no words. */
export function TerminalView({conversation, run, shell, job, shells, phone, restart}: {
  conversation: string; run: string; shell: number; job: number; shells?: Shells; phone: boolean
  /** Puts a new shell in the place of one that ended. */
  restart: () => void
}) {
  const [finding, setFinding] = useState(false)
  const [ended, setEnded] = useState('')
  const url = conversationEndpoint(conversation) + (job ? '/background/' + job : '/terminals/' + shell) + '/ws?run=' + encodeURIComponent(run)
  const command = shells?.jobs.find(j => j.n === job), own = shells?.shells.find(s => s.n === shell), why = own?.end || ended
  useActions({findOutput: () => setFinding(true)})
  return <div className="pbody flush terminal-view">
    {command && <VisibleClock active={!command.ended_at}><div className="fbar"><i className={'dot s6 ' + (!command.ended_at ? 'run pulse' : command.exit_code || command.stopped ? 'err' : 'ok')}/>
      <code className="what mono" title={hideSecrets(command.command)}>{oneLine(command.command)}</code>{!command.ended_at && <WorkTime since={command.started_at}/>}
      <JobControls conversation={conversation} job={command} run={run}/></div></VisibleClock>}
    <div className="screen"><Screen url={url} readOnly={!!job} phone={phone} finding={finding} closeFind={() => setFinding(false)} onEnd={setEnded}/></div>
    {why && <div className="tend"><i className={'dot s6 ' + ((job ? command?.exit_code || command?.stopped : own?.exit) ? 'err' : 'ok')}/>{why}
      {!job && <button type="button" className="btn" onClick={restart}><Icon name="refresh"/>{say('다시 시작')}</button>}</div>}
  </div>
}
